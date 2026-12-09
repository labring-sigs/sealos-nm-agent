#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CHART_DIR="$ROOT_DIR/deploy/charts/sealos-nm-agent"
export CHART_DIR
ENTRYPOINT="$ROOT_DIR/deploy/entrypoint.sh"

TMP_ROOT="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_ROOT"
}
trap cleanup EXIT

assert_contains() {
  local haystack_file="$1"
  local needle="$2"
  if ! grep -Fq -- "$needle" "$haystack_file"; then
    echo "Assertion failed: expected '$needle' in $haystack_file" >&2
    cat "$haystack_file" >&2
    exit 1
  fi
}

assert_not_contains() {
  local haystack_file="$1"
  local needle="$2"
  if grep -Fq -- "$needle" "$haystack_file"; then
    echo "Assertion failed: did not expect '$needle' in $haystack_file" >&2
    cat "$haystack_file" >&2
    exit 1
  fi
}

echo "=== 1. Helm multi-scenario template contract tests ==="

# Negative test: both db.uri and db.existingSecret empty must fail rendering.
if helm template sealos-nm-agent "$CHART_DIR" -n sealos-system >/dev/null 2>"$TMP_ROOT/helm-empty-db.err"; then
  echo "Assertion failed: expected helm template with empty db.uri and db.existingSecret to fail" >&2
  exit 1
fi
assert_contains "$TMP_ROOT/helm-empty-db.err" "Either db.uri or db.existingSecret must be set"

default_out="$TMP_ROOT/helm-default.yaml"
helm template sealos-nm-agent "$CHART_DIR" -n sealos-system \
  --set db.uri="mongodb://user:pass@mongo:27017/?authSource=admin" > "$default_out"
assert_contains "$default_out" "kind: ServiceAccount"
assert_contains "$default_out" "kind: ClusterRole"
assert_contains "$default_out" "kind: ClusterRoleBinding"
assert_contains "$default_out" "kind: Secret"
assert_contains "$default_out" "name: nm-db-conn-credential"
assert_contains "$default_out" "name: agent-env"
assert_contains "$default_out" "name: nm-agent-config"
assert_contains "$default_out" "MONGO_URI: \"mongodb://user:pass@mongo:27017/?authSource=admin\""
assert_contains "$default_out" "kind: DaemonSet"
assert_contains "$default_out" "kind: CronJob"
assert_contains "$default_out" "TS_BATCH_SIZE: \"10000\""
assert_contains "$default_out" "TS_FORCE_GENERAL_COLL: \"false\""
assert_contains "$default_out" "TS_DB_EXPIRE_AFTER: \"36h\""
assert_contains "$default_out" "ENABLE_HOST_TRAFFIC: \"false\""
assert_contains "$default_out" "image: \"ghcr.io/labring-sigs/sealos-nm-agent:latest\""
assert_not_contains "$default_out" "kind: Namespace"
assert_not_contains "$default_out" "PTS_BATCH_SIZE"
assert_not_contains "$default_out" "hostNetwork"
assert_not_contains "$default_out" "name: host-netns"
assert_not_contains "$default_out" "ubuntu:24.04"
assert_not_contains "$default_out" "host-proc"
assert_not_contains "$default_out" "HOST_NETNS_PATH"
assert_not_contains "$default_out" "container.apparmor.security.beta.kubernetes.io/host-netns"

host_out="$TMP_ROOT/helm-enable-host-traffic.yaml"
helm template sealos-nm-agent "$CHART_DIR" -n sealos-system \
  --set db.uri="mongodb://user:pass@mongo:27017/?authSource=admin" \
  --set agent.enableHostTraffic=true > "$host_out"
assert_contains "$host_out" "ENABLE_HOST_TRAFFIC: \"true\""
assert_not_contains "$host_out" "name: host-netns"
assert_not_contains "$host_out" "ubuntu:24.04"
assert_not_contains "$host_out" "container.apparmor.security.beta.kubernetes.io/host-netns"
assert_not_contains "$host_out" "name: host-proc"
assert_not_contains "$host_out" "name: HOST_NETNS_PATH"

existing_secret_out="$TMP_ROOT/helm-existing-secret.yaml"
helm template sealos-nm-agent "$CHART_DIR" -n custom-ns \
  --set cleanup.enabled=false \
  --set db.existingSecret=my-existing-secret \
  --set "agent.hostDevs=ens4\,ens8" > "$existing_secret_out"
assert_not_contains "$existing_secret_out" "kind: Namespace"
assert_contains "$existing_secret_out" "namespace: custom-ns"
assert_contains "$existing_secret_out" "name: my-existing-secret"
assert_contains "$existing_secret_out" "HDW_HOST_DEVS: \"ens4,ens8\""
assert_not_contains "$existing_secret_out" "kind: CronJob"
assert_not_contains "$existing_secret_out" "kind: Secret"
assert_not_contains "$existing_secret_out" "name: nm-agent-config"

no_nm_cfg_out="$TMP_ROOT/helm-no-nm-agent-config.yaml"
helm template sealos-nm-agent "$CHART_DIR" -n sealos-system \
  --set db.uri="mongodb://user:pass@mongo:27017/?authSource=admin" \
  --set sealosConfig.createNmAgentConfig=false > "$no_nm_cfg_out"
assert_contains "$no_nm_cfg_out" "kind: Secret"
assert_not_contains "$no_nm_cfg_out" "name: nm-agent-config"

gw_values="$TMP_ROOT/gateway-values.yaml"
cat > "$gw_values" <<'EOF'
db:
  uri: mongodb://user:pass@mongo:27017/?authSource=admin
agent:
  batchSize: 15000
  hostDevs:
    - ens4
    - ens8
  gatewayPods:
    - namespace: higress-system
      labels:
        app: higress-gateway
EOF
gw_out="$TMP_ROOT/helm-gateway.yaml"
helm template sealos-nm-agent "$CHART_DIR" -n sealos-system -f "$gw_values" > "$gw_out"
assert_contains "$gw_out" "TS_BATCH_SIZE: \"15000\""
assert_contains "$gw_out" "HDW_HOST_DEVS: \"ens4,ens8\""
assert_contains "$gw_out" "CLS_GATEWAY_PODS:"
assert_contains "$gw_out" "app: higress-gateway"

echo "=== 2. Entrypoint parameter priority and edge case tests ==="

setup_mock_env() {
  local case_dir="$1"
  mkdir -p "$case_dir/bin" "$case_dir/sealos/scripts" "$case_dir/sealos/values"

  cat > "$case_dir/bin/helm" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" == "status" ]]; then
  if [[ "${MOCK_HELM_RELEASE_EXISTS:-false}" == "true" ]]; then
    exit 0
  fi
  exit 1
fi
if [[ "${1:-}" == "uninstall" ]]; then
  echo "UNINSTALLED:$*" >> "${MOCK_LOG}"
  exit 0
fi
if [[ "${1:-}" == "upgrade" ]]; then
  echo "HELM_ARGS:$*" >> "${MOCK_LOG}"
  release_name="${3:-nm-agent}"
  shift 4 # upgrade -i <release> <chart>
  render_args=()
  ns="default"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      -n)
        ns="$2"
        shift 2
        ;;
      --create-namespace)
        shift
        ;;
      *)
        render_args+=("$1")
        shift
        ;;
    esac
  done
  "${REAL_HELM}" template "$release_name" "${CHART_DIR}" -n "$ns" "${render_args[@]}" > "${MOCK_RENDERED}"
  exit 0
fi
echo "Unexpected helm invocation: $*" >&2
exit 1
EOF
  chmod +x "$case_dir/bin/helm"

  cat > "$case_dir/bin/ip" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == "route show default" ]]; then
  echo "default via 10.10.0.1 dev ens3 proto dhcp metric 100"
  echo "default via 10.244.0.1 dev cilium_host scope link"
  exit 0
fi
if [[ "$*" == "-o addr show dev ens3 scope global" ]]; then
  echo "2: ens3    inet 10.10.0.15/24 brd 10.10.0.255 scope global dynamic ens3"
  exit 0
fi
exit 0
EOF
  chmod +x "$case_dir/bin/ip"

  cat > "$case_dir/bin/kubectl" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == *"configmap sealos-config"* ]]; then
  printf '%s' "${MOCK_SEALOS_CONFIG_DB_URI:-}"
  exit 0
fi
exit 1
EOF
  chmod +x "$case_dir/bin/kubectl"
}

REAL_HELM="$(command -v helm)"
export REAL_HELM

# Case A: Non-Sealos K8s cluster with explicit DB_URI and fallback defaults + ip detection
case_a="$TMP_ROOT/case_a"
setup_mock_env "$case_a"
PATH="$case_a/bin:$PATH" \
  MOCK_LOG="$case_a/calls.log" \
  MOCK_RENDERED="$case_a/rendered.yaml" \
  SEALOS_TOOLS_PATH="$case_a/sealos/scripts/nonexistent.sh" \
  SEALOS_VALUES_DIR="$case_a/sealos/values" \
  DB_URI="mongodb://user:pass@10.0.0.2:27017/?authSource=admin" \
  bash "$ENTRYPOINT"
assert_contains "$case_a/calls.log" "HELM_ARGS:upgrade -i nm-agent ${CHART_DIR} -n sealos-system --create-namespace"
assert_contains "$case_a/rendered.yaml" "HDW_HOST_DEVS: \"eth0\""
assert_contains "$case_a/rendered.yaml" "CLS_POD_CIDR_LIST: \"10.0.0.0/10\""
assert_contains "$case_a/rendered.yaml" "CLS_NODE_CIDR_LIST: \"10.10.0.15/24\""
assert_contains "$case_a/rendered.yaml" "MONGO_URI: \"mongodb://user:pass@10.0.0.2:27017/?authSource=admin\""
assert_contains "$case_a/rendered.yaml" "kind: Secret"

# Case B: Sealos cluster auto-detection + custom values overlay
case_b="$TMP_ROOT/case_b"
setup_mock_env "$case_b"
cat > "$case_b/sealos/scripts/tools.sh" <<'EOF'
read_yaml_file_path() {
  case "$1" in
    .global.network.cilium.ebpf) echo "true" ;;
    .global.network.cilium.ringbuf) echo "true" ;;
    .global.network.cilium.interface) echo "bond0,eth1" ;;
    .global.cluster.podCIDR) echo "100.64.0.0/12" ;;
    *) echo "" ;;
  esac
}
EOF
cat > "$case_b/sealos/values/sealos-nm-agent.yaml" <<'EOF'
agent:
  batchSize: "25000"
EOF
PATH="$case_b/bin:$PATH" \
  MOCK_LOG="$case_b/calls.log" \
  MOCK_RENDERED="$case_b/rendered.yaml" \
  MOCK_SEALOS_CONFIG_DB_URI="mongodb://sealos:secret@mongo.sealos-system.svc:27017" \
  SEALOS_TOOLS_PATH="$case_b/sealos/scripts/tools.sh" \
  SEALOS_VALUES_DIR="$case_b/sealos/values" \
  bash "$ENTRYPOINT"
assert_contains "$case_b/rendered.yaml" "HDW_HOST_DEVS: \"bond0,eth1\""
assert_contains "$case_b/rendered.yaml" "CLS_POD_CIDR_LIST: \"100.64.0.0/12\""
assert_contains "$case_b/rendered.yaml" "TS_BATCH_SIZE: \"25000\""
assert_contains "$case_b/rendered.yaml" "MONGO_URI: \"mongodb://sealos:secret@mongo.sealos-system.svc:27017\""

# Case C: Explicit ENV overrides Sealos auto-detection and overlay, including multi-NIC
case_c="$TMP_ROOT/case_c"
setup_mock_env "$case_c"
cp "$case_b/sealos/scripts/tools.sh" "$case_c/sealos/scripts/tools.sh"
cp "$case_b/sealos/values/sealos-nm-agent.yaml" "$case_c/sealos/values/sealos-nm-agent.yaml"
PATH="$case_c/bin:$PATH" \
  MOCK_LOG="$case_c/calls.log" \
  MOCK_RENDERED="$case_c/rendered.yaml" \
  MOCK_SEALOS_CONFIG_DB_URI="mongodb://ignored@mongo:27017" \
  SEALOS_TOOLS_PATH="$case_c/sealos/scripts/tools.sh" \
  SEALOS_VALUES_DIR="$case_c/sealos/values" \
  MONGO_URI="mongodb://explicit:p@ss#1@192.168.1.10:27017" \
  HOST_DEVS="ens4,ens8" \
  NODE_CIDR="192.168.10.0/24" \
  POD_CIDR="172.20.0.0/16" \
  TS_BATCH_SIZE="50000" \
  ENABLE_HOST_TRAFFIC="true" \
  DEBUG_ENABLED="true" \
  CLEANUP_ENABLED="false" \
  bash "$ENTRYPOINT"
assert_contains "$case_c/rendered.yaml" "HDW_HOST_DEVS: \"ens4,ens8\""
assert_contains "$case_c/rendered.yaml" "CLS_NODE_CIDR_LIST: \"192.168.10.0/24\""
assert_contains "$case_c/rendered.yaml" "CLS_POD_CIDR_LIST: \"172.20.0.0/16\""
assert_contains "$case_c/rendered.yaml" "TS_BATCH_SIZE: \"50000\""
assert_contains "$case_c/rendered.yaml" "ENABLE_HOST_TRAFFIC: \"true\""
assert_contains "$case_c/rendered.yaml" "DEBUG_ENABLED: \"true\""
assert_contains "$case_c/rendered.yaml" "MONGO_URI: \"mongodb://explicit:p@ss#1@192.168.1.10:27017\""
assert_not_contains "$case_c/rendered.yaml" "kind: CronJob"
assert_not_contains "$case_c/rendered.yaml" "name: host-netns"
assert_not_contains "$case_c/rendered.yaml" "ubuntu:24.04"

# Case D: DB_SECRET mode without DB_URI uses existing Secret and skips creating Secret/nm-agent-config
case_d_secret="$TMP_ROOT/case_d_secret"
setup_mock_env "$case_d_secret"
PATH="$case_d_secret/bin:$PATH" \
  MOCK_LOG="$case_d_secret/calls.log" \
  MOCK_RENDERED="$case_d_secret/rendered.yaml" \
  SEALOS_TOOLS_PATH="$case_d_secret/sealos/scripts/nonexistent.sh" \
  SEALOS_VALUES_DIR="$case_d_secret/sealos/values" \
  DB_SECRET="precreated-mongo-secret" \
  bash "$ENTRYPOINT"
assert_contains "$case_d_secret/rendered.yaml" "name: precreated-mongo-secret"
assert_not_contains "$case_d_secret/rendered.yaml" "kind: Secret"
assert_not_contains "$case_d_secret/rendered.yaml" "name: nm-agent-config"

# Case E: Cilium ebpf=false skips & cleans up existing release; FORCE_INSTALL=true overrides
case_e="$TMP_ROOT/case_e"
setup_mock_env "$case_e"
cat > "$case_e/sealos/scripts/tools.sh" <<'EOF'
read_yaml_file_path() {
  case "$1" in
    .global.network.cilium.ebpf) echo "false" ;;
    .global.network.cilium.ringbuf) echo "true" ;;
    *) echo "" ;;
  esac
}
EOF
PATH="$case_e/bin:$PATH" \
  MOCK_LOG="$case_e/calls.log" \
  MOCK_RENDERED="$case_e/rendered.yaml" \
  MOCK_HELM_RELEASE_EXISTS="true" \
  SEALOS_TOOLS_PATH="$case_e/sealos/scripts/tools.sh" \
  SEALOS_VALUES_DIR="$case_e/sealos/values" \
  DB_URI="mongodb://user:pass@10.0.0.2:27017" \
  bash "$ENTRYPOINT"
assert_contains "$case_e/calls.log" "UNINSTALLED:uninstall nm-agent -n sealos-system"
assert_not_contains "$case_e/calls.log" "HELM_ARGS:"

PATH="$case_e/bin:$PATH" \
  MOCK_LOG="$case_e/calls_force.log" \
  MOCK_RENDERED="$case_e/rendered_force.yaml" \
  MOCK_HELM_RELEASE_EXISTS="true" \
  SEALOS_TOOLS_PATH="$case_e/sealos/scripts/tools.sh" \
  SEALOS_VALUES_DIR="$case_e/sealos/values" \
  DB_URI="mongodb://user:pass@10.0.0.2:27017" \
  FORCE_INSTALL="true" \
  bash "$ENTRYPOINT"
assert_contains "$case_e/calls_force.log" "HELM_ARGS:"

# Case F: Missing both DB_URI and DB_SECRET exits non-zero
case_f="$TMP_ROOT/case_f"
setup_mock_env "$case_f"
if PATH="$case_f/bin:$PATH" \
  MOCK_LOG="$case_f/calls.log" \
  MOCK_RENDERED="$case_f/rendered.yaml" \
  SEALOS_TOOLS_PATH="$case_f/sealos/scripts/nonexistent.sh" \
  SEALOS_VALUES_DIR="$case_f/sealos/values" \
  bash "$ENTRYPOINT" >/dev/null 2>"$case_f/err.log"; then
  echo "Assertion failed: expected missing DB_URI and DB_SECRET to fail" >&2
  exit 1
fi
assert_contains "$case_f/err.log" "both DB_URI (or MONGO_URI) and DB_SECRET are empty"

echo "ALL_TESTS_PASSED"
