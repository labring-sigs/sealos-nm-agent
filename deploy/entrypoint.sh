#!/usr/bin/env bash
set -euo pipefail

NAMESPACE="${NAMESPACE:-sealos-system}"
RELEASE_NAME="${RELEASE_NAME:-nm-agent}"
CHART_DIR="${CHART_DIR:-./charts/sealos-nm-agent}"
SEALOS_TOOLS_PATH="${SEALOS_TOOLS_PATH:-/root/.sealos/cloud/scripts/tools.sh}"
SEALOS_VALUES_DIR="${SEALOS_VALUES_DIR:-/root/.sealos/cloud/values/default}"
SEALOS_CONFIG_NAMESPACE="${SEALOS_CONFIG_NAMESPACE:-sealos-system}"
USER_VALUES_FILE="${USER_VALUES_FILE:-}"

DB_URI="${DB_URI:-}"
MONGO_URI="${MONGO_URI:-}"
DB_SECRET="${DB_SECRET:-}"
DB_NAME="${DB_NAME:-sealos-networkmanager}"
NODE_CIDR="${NODE_CIDR:-}"
POD_CIDR="${POD_CIDR:-}"
HOST_DEVS="${HOST_DEVS:-}"
ENABLE_HOST_TRAFFIC="${ENABLE_HOST_TRAFFIC:-}"
TS_BATCH_SIZE="${TS_BATCH_SIZE:-}"
TS_FORCE_GENERAL_COLL="${TS_FORCE_GENERAL_COLL:-}"
TS_DB_EXPIRE_AFTER="${TS_DB_EXPIRE_AFTER:-}"
DEBUG_ENABLED="${DEBUG_ENABLED:-}"
CLEANUP_ENABLED="${CLEANUP_ENABLED:-}"
FORCE_INSTALL="${FORCE_INSTALL:-false}"
HELM_EXTRA_ARGS="${HELM_EXTRA_ARGS:-}"

HAS_SEALOS_TOOLS=false
if [ -f "$SEALOS_TOOLS_PATH" ]; then
  # shellcheck source=/dev/null
  source "$SEALOS_TOOLS_PATH"
  HAS_SEALOS_TOOLS=true
fi

read_sealos_yaml() {
  local path="$1"
  if [ "$HAS_SEALOS_TOOLS" = "true" ] && command -v read_yaml_file_path >/dev/null 2>&1; then
    local val
    val="$(read_yaml_file_path "$path" 2>/dev/null || true)"
    if [ "$val" != "null" ]; then
      printf '%s' "$val"
    fi
  fi
}

yaml_quote() {
  local val="$1"
  val="${val//\'/\'\'}"
  printf "'%s'" "$val"
}

normalize_bool() {
  local val="$1"
  local name="$2"
  case "$val" in
    true|TRUE|True|1)
      printf 'true'
      ;;
    false|FALSE|False|0)
      printf 'false'
      ;;
    *)
      echo "Error: invalid boolean value '$val' for $name (expected true or false)." >&2
      exit 1
      ;;
  esac
}

resolve_writable_user_values_file() {
  local primary_file="${SEALOS_VALUES_DIR}/sealos-nm-agent/nm-agent-values.yaml"
  local fallback_file="${HOME:-/tmp}/.sealos/sealos-nm-agent/nm-agent-values.yaml"

  if [ -f "$primary_file" ]; then
    printf '%s' "$primary_file"
    return 0
  fi

  local primary_dir
  primary_dir="$(dirname "$primary_file")"
  if mkdir -p "$primary_dir" 2>/dev/null && [ -w "$primary_dir" ]; then
    printf '%s' "$primary_file"
    return 0
  fi

  printf '%s' "$fallback_file"
}

# Check Cilium eBPF / ringbuf prerequisites on Sealos environments unless overridden.
if [ "$HAS_SEALOS_TOOLS" = "true" ]; then
  cilium_ebpf="$(read_sealos_yaml '.global.network.cilium.ebpf')"
  cilium_ringbuf="$(read_sealos_yaml '.global.network.cilium.ringbuf')"

  if [ "$cilium_ebpf" = "false" ] || [ "$cilium_ringbuf" = "false" ]; then
    if [ "$FORCE_INSTALL" != "true" ]; then
      echo "Notice: Cilium eBPF (${cilium_ebpf:-unset}) or ringbuf (${cilium_ringbuf:-unset}) is disabled; skipping sealos-nm-agent installation (set FORCE_INSTALL=true to override)."
      if helm status "$RELEASE_NAME" -n "$NAMESPACE" >/dev/null 2>&1; then
        echo "Cleaning up existing Helm release $RELEASE_NAME in namespace $NAMESPACE..."
        helm uninstall "$RELEASE_NAME" -n "$NAMESPACE"
      fi
      exit 0
    fi
    echo "Warning: FORCE_INSTALL=true is set; proceeding despite Cilium eBPF/ringbuf setting."
  fi
fi

# Resolve DB configuration: explicit DB_SECRET or (DB_URI > MONGO_URI > Sealos sealos-config ConfigMap).
explicit_db_uri=""
if [ -n "$DB_URI" ]; then
  explicit_db_uri="$DB_URI"
elif [ -n "$MONGO_URI" ]; then
  explicit_db_uri="$MONGO_URI"
fi

resolved_db_uri="$explicit_db_uri"
if [ -z "$resolved_db_uri" ] && [ -z "$DB_SECRET" ]; then
  resolved_db_uri="$(kubectl get configmap sealos-config -n "$SEALOS_CONFIG_NAMESPACE" -o jsonpath='{.data.databaseNmAgentMongodbURI}' 2>/dev/null || true)"
fi

if [ -z "$resolved_db_uri" ] && [ -z "$DB_SECRET" ]; then
  echo "Error: both DB_URI (or MONGO_URI) and DB_SECRET are empty. Provide -e DB_URI=<uri> or -e DB_SECRET=<secret-name>, or ensure ConfigMap sealos-config in namespace $SEALOS_CONFIG_NAMESPACE defines data.databaseNmAgentMongodbURI." >&2
  exit 1
fi

# Resolve HOST_DEVS: explicit HOST_DEVS > Sealos cilium.interface > eth0.
resolved_host_devs="$HOST_DEVS"
if [ -z "$resolved_host_devs" ]; then
  resolved_host_devs="$(read_sealos_yaml '.global.network.cilium.interface')"
fi
if [ -z "$resolved_host_devs" ]; then
  resolved_host_devs="eth0"
fi

# Resolve POD_CIDR: explicit POD_CIDR > Sealos global.cluster.podCIDR > 10.0.0.0/10.
resolved_pod_cidr="$POD_CIDR"
if [ -z "$resolved_pod_cidr" ]; then
  resolved_pod_cidr="$(read_sealos_yaml '.global.cluster.podCIDR')"
fi
if [ -z "$resolved_pod_cidr" ]; then
  resolved_pod_cidr="10.0.0.0/10"
fi

# Resolve NODE_CIDR: explicit NODE_CIDR > default route interface address.
resolved_node_cidr="$NODE_CIDR"
if [ -z "$resolved_node_cidr" ]; then
  default_iface="$(ip route show default 2>/dev/null | grep -v cilium_host | head -n 1 | awk '{for (i = 1; i <= NF; i++) if ($i == "dev") {print $(i + 1); exit}}' || true)"
  if [ -n "$default_iface" ]; then
    resolved_node_cidr="$(ip -o addr show dev "$default_iface" scope global 2>/dev/null | awk '{print $4}' | head -n 1 || true)"
  fi
fi

tmp_dir="$(mktemp -d)"
cleanup_tmp() {
  rm -rf "$tmp_dir"
}
trap cleanup_tmp EXIT

detected_values_file="$tmp_dir/detected-values.yaml"
explicit_values_file="$tmp_dir/explicit-values.yaml"

{
  echo "db:"
  if [ -n "$DB_SECRET" ]; then
    echo "  existingSecret: $(yaml_quote "$DB_SECRET")"
  fi
  if [ -n "$resolved_db_uri" ]; then
    echo "  uri: $(yaml_quote "$resolved_db_uri")"
  fi
  echo "  name: $(yaml_quote "$DB_NAME")"
  echo "agent:"
  echo "  hostDevs: $(yaml_quote "$resolved_host_devs")"
  echo "  podCidrList: $(yaml_quote "$resolved_pod_cidr")"
  echo "  nodeCidrList: $(yaml_quote "$resolved_node_cidr")"
} >"$detected_values_file"

{
  if [ -n "$DB_SECRET" ] || [ -n "$explicit_db_uri" ] || [ "$DB_NAME" != "sealos-networkmanager" ]; then
    echo "db:"
    if [ -n "$DB_SECRET" ]; then
      echo "  existingSecret: $(yaml_quote "$DB_SECRET")"
    fi
    if [ -n "$explicit_db_uri" ]; then
      echo "  uri: $(yaml_quote "$explicit_db_uri")"
    fi
    if [ "$DB_NAME" != "sealos-networkmanager" ]; then
      echo "  name: $(yaml_quote "$DB_NAME")"
    fi
  fi

  has_agent_override=false
  if [ -n "$HOST_DEVS" ] || [ -n "$POD_CIDR" ] || [ -n "$NODE_CIDR" ] || [ -n "$TS_BATCH_SIZE" ] || [ -n "$TS_FORCE_GENERAL_COLL" ] || [ -n "$TS_DB_EXPIRE_AFTER" ] || [ -n "$DEBUG_ENABLED" ] || [ -n "$ENABLE_HOST_TRAFFIC" ]; then
    has_agent_override=true
  fi
  if [ "$has_agent_override" = "true" ]; then
    echo "agent:"
    [ -n "$HOST_DEVS" ] && echo "  hostDevs: $(yaml_quote "$HOST_DEVS")"
    [ -n "$POD_CIDR" ] && echo "  podCidrList: $(yaml_quote "$POD_CIDR")"
    [ -n "$NODE_CIDR" ] && echo "  nodeCidrList: $(yaml_quote "$NODE_CIDR")"
    [ -n "$TS_BATCH_SIZE" ] && echo "  batchSize: $(yaml_quote "$TS_BATCH_SIZE")"
    [ -n "$TS_FORCE_GENERAL_COLL" ] && echo "  forceGeneralColl: $(normalize_bool "$TS_FORCE_GENERAL_COLL" "TS_FORCE_GENERAL_COLL")"
    [ -n "$TS_DB_EXPIRE_AFTER" ] && echo "  dbExpireAfter: $(yaml_quote "$TS_DB_EXPIRE_AFTER")"
    [ -n "$DEBUG_ENABLED" ] && echo "  debugEnabled: $(normalize_bool "$DEBUG_ENABLED" "DEBUG_ENABLED")"
    [ -n "$ENABLE_HOST_TRAFFIC" ] && echo "  enableHostTraffic: $(normalize_bool "$ENABLE_HOST_TRAFFIC" "ENABLE_HOST_TRAFFIC")"
  fi

  if [ -n "$CLEANUP_ENABLED" ]; then
    echo "cleanup:"
    echo "  enabled: $(normalize_bool "$CLEANUP_ENABLED" "CLEANUP_ENABLED")"
  fi
} >"$explicit_values_file"

helm_args=(
  upgrade -i "$RELEASE_NAME" "$CHART_DIR"
  -n "$NAMESPACE"
  --create-namespace
  -f "$detected_values_file"
)

if [ -z "$USER_VALUES_FILE" ] && [ "$HAS_SEALOS_TOOLS" = "true" ] && declare -F helm_default_values >/dev/null 2>&1; then
  helm_default_output="$(helm_default_values sealos-nm-agent nm-agent-values.yaml "${CHART_DIR}/nm-agent-values.yaml")"
  if [ -n "$helm_default_output" ]; then
    IFS=$' \t\n' read -r -d '' -a default_values_args < <(printf '%s\0' "$helm_default_output") || true
    helm_args+=("${default_values_args[@]}")
    echo "Using Sealos default values: $helm_default_output"
  fi
else
  user_values_file="$USER_VALUES_FILE"
  if [ -z "$user_values_file" ]; then
    user_values_file="$(resolve_writable_user_values_file)"
  fi
  if [ ! -f "$user_values_file" ]; then
    mkdir -p "$(dirname "$user_values_file")"
    cp "${CHART_DIR}/nm-agent-values.yaml" "$user_values_file"
    echo "Initialized persisted user values at $user_values_file"
  else
    echo "Using existing persisted user values at $user_values_file"
  fi
  helm_args+=(-f "$user_values_file")
fi

if [ "$HAS_SEALOS_TOOLS" = "true" ]; then
  for overlay in \
    "${SEALOS_VALUES_DIR}/nm-agent.yaml" \
    "${SEALOS_VALUES_DIR}/nm-agent.yml" \
    "${SEALOS_VALUES_DIR}/sealos-nm-agent.yaml" \
    "${SEALOS_VALUES_DIR}/sealos-nm-agent.yml"; do
    if [ -f "$overlay" ]; then
      helm_args+=(-f "$overlay")
    fi
  done
fi

helm_args+=(-f "$explicit_values_file")

if [ -n "$HELM_EXTRA_ARGS" ]; then
  read -r -a extra_args <<< "$HELM_EXTRA_ARGS"
  helm_args+=("${extra_args[@]}")
fi

echo "Installing/upgrading Helm release $RELEASE_NAME in namespace $NAMESPACE..."
echo "Resolved config: HOST_DEVS=$resolved_host_devs POD_CIDR=$resolved_pod_cidr NODE_CIDR=${resolved_node_cidr:-<empty>} DB_NAME=$DB_NAME DB_SECRET=${DB_SECRET:-<none>}"
helm "${helm_args[@]}"
