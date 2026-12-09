# Cluster Image & Helm Chart Test Plan and Report

## 1. Test Scope

- **Helm Chart (`charts/sealos-nm-agent/`)**: schema, lint, multi-scenario template rendering, environment variable alignment with `internal/conf/conf.go`, and `agent.enableHostTraffic` / `cleanup` / `existingSecret` / `nm-agent-config` toggles.
- **Cluster Image (`cluster_image/Kubefile`, `cluster_image/entrypoint.sh`)**: `shellcheck` static analysis, mocked integration tests for parameter priority (`explicit ENV > Sealos auto-detection > fallback defaults`), Cilium eBPF/ringbuf gate & `FORCE_INSTALL` override, multi-NIC handling, and missing `DB_URI` failure handling.
- **Legacy Cleanup & Manifests (`deploy/`, `Makefile`)**: removal of `cluster_image/latest/`, updated `deploy/` manifests (`sealos-system` & `ghcr.io/labring-sigs/sealos-nm-agent:latest`), removal of `PTS_BATCH_SIZE` typo, and working `Makefile` targets (`helm-lint`, `helm-template`).
- **GitHub Actions (`.github/workflows/cluster-image-publish.yml`)**: PR validation (lint, mocked entrypoint tests, multi-arch `sealos registry save` + `sealos --storage-driver vfs build` without pushing) and existing `CI` workflow.
- **Out of Scope (Owner Decision #5)**: Live cluster deployment (`sealos run` on an active Kubernetes/Sealos cluster) is explicitly deferred to the Owner.

## 2. Preconditions

- Local environment: macOS with `helm` (`v3.16.2`), `yq`, `jq`, `bash`, `shellcheck`, `go`.
- CI environment: GitHub Actions `ubuntu-24.04` (`amd64`) and `ubuntu-24.04-arm` (`arm64`) with `helm`, `sealos`, `shellcheck`.

## 3. Test Cases

| ID | Category | Test Case | Steps | Expected Result | Status |
| :--- | :--- | :--- | :--- | :--- | :--- |
| TC-01 | Legacy & Repo | Legacy cleanup & reference check | Verify `cluster_image/latest/` does not exist; grep for `PTS_BATCH_SIZE:`, `dinoallo`, `docker.io/user`, `deploy/kustomize` | No `cluster_image/latest/`, no `PTS_BATCH_SIZE:`, no `dinoallo` in manifests/workflows, no broken `predeploy` target | Passed |
| TC-02 | Helm | Chart lint | Run `helm lint charts/sealos-nm-agent` and `make helm-lint` | Lint passes with 0 errors | Passed |
| TC-03 | Helm | Default template rendering | Run `helm template sealos-nm-agent charts/sealos-nm-agent -n sealos-system` | Renders `ServiceAccount`, `ClusterRole`, `ClusterRoleBinding`, `Secret`, `ConfigMap/agent-env`, `ConfigMap/nm-agent-config` (ns `sealos-system`), `DaemonSet`, `CronJob`; `agent-env` matches `internal/conf/conf.go` with `TS_BATCH_SIZE="10000"` and `ENABLE_HOST_TRAFFIC="false"`; no `host-netns` initContainer, `ubuntu:24.04`, `host-proc`, or `HOST_NETNS_PATH` | Passed |
| TC-04 | Helm | `agent.enableHostTraffic=true` rendering | Render with `--set agent.enableHostTraffic=true` | `ENABLE_HOST_TRAFFIC="true"` rendered in `ConfigMap/agent-env`; DaemonSet follows `deploy/daemonset_deploy.yaml` without `host-netns` initContainer, `ubuntu:24.04`, AppArmor annotation, `HOST_NETNS_PATH`, or `host-proc` volume | Passed |
| TC-05 | Helm | `cleanup.enabled=false` & `db.existingSecret` & `sealosConfig.createNmAgentConfig=false` & custom namespace | Render with `-n custom-ns` and those flags | `CronJob` omitted, `Secret` omitted and `secretKeyRef` points to `existingSecret`, `nm-agent-config` omitted, resources rendered in `namespace: custom-ns`, no `Namespace` resource rendered | Passed |
| TC-06 | Helm | Multi-NIC `agent.hostDevs` & `agent.gatewayPods` | Render with `--set "agent.hostDevs=ens4\,ens8"` and slice YAML values | `HDW_HOST_DEVS: "ens4,ens8"` and `CLS_GATEWAY_PODS` rendered accurately | Passed |
| TC-07 | Script | `shellcheck` on `cluster_image/entrypoint.sh` & `hack/test-cluster-image.sh` | Run `make shellcheck` and `shellcheck cluster_image/entrypoint.sh hack/test-cluster-image.sh` | 0 warnings, 0 errors | Passed |
| TC-08 | Script | Non-Sealos K8s fallback & `ip` detection | Run `entrypoint.sh` without `tools.sh`, with mocked `ip`, `kubectl`, `helm`, `-e DB_URI=...` | Skips `tools.sh` cleanly, detects `NODE_CIDR` (`10.10.0.15/24`) via `ip`, defaults `HOST_DEVS=eth0`, `POD_CIDR=10.0.0.0/10`, invokes `helm upgrade --install` | Passed |
| TC-09 | Script | Sealos auto-detection + overlay | Run `entrypoint.sh` with mocked `tools.sh`, `sealos-config` ConfigMap, and `sealos-nm-agent.yaml` overlay | Reads `HOST_DEVS` (`bond0,eth1`), `POD_CIDR` (`100.64.0.0/12`) from `tools.sh`, `DB_URI` from `sealos-config`, passes overlay `-f` (`TS_BATCH_SIZE="25000"`) | Passed |
| TC-10 | Script | Explicit ENV precedence & multi-NIC | Run `entrypoint.sh` with Sealos mocks AND explicit `MONGO_URI`, `HOST_DEVS=ens4,ens8`, `NODE_CIDR`, `POD_CIDR`, `TS_BATCH_SIZE=50000`, `ENABLE_HOST_TRAFFIC=true`, `DEBUG_ENABLED=true`, `CLEANUP_ENABLED=false` | Explicit ENV overrides Sealos values & overlay; `HDW_HOST_DEVS` preserves `ens4,ens8`; `ENABLE_HOST_TRAFFIC="true"` set via `agent.enableHostTraffic` without injecting `host-netns` or `ubuntu:24.04` | Passed |
| TC-11 | Script | Cilium `ebpf=false` / `ringbuf=false` gate | Run with `.global.network.cilium.ebpf=false` (and existing release), then repeat with `FORCE_INSTALL=true` | Without override: uninstalls existing release and exits 0 without installing; with `FORCE_INSTALL=true`: proceeds with `helm upgrade --install` | Passed |
| TC-12 | Script | Missing `DB_URI` failure | Run without `DB_URI`, `MONGO_URI`, or `sealos-config` | Exits non-zero with `Error: DB_URI is empty` | Passed |
| TC-13 | CI / Cluster Image | PR cluster image multi-arch build | Trigger `cluster-image-publish.yml` via PR | `amd64` and `arm64` jobs complete `helm lint`, `shellcheck`, entrypoint tests, `sealos registry save`, and `sealos --storage-driver vfs build` without pushing tags | Pending CI |
| TC-14 | Live Cluster | `sealos run` on real K8s/Sealos cluster | Deferred | **Skipped (per Owner Decision #5)** — to be verified by Owner on target cluster | Skipped |

## 4. Execution Results

- **Local verification date**: `2026-12-09`
- **Commands executed**:
  - `make helm-lint`: passed (`1 chart(s) linted, 0 chart(s) failed`)
  - `make helm-template`: passed
  - `make shellcheck` & `shellcheck cluster_image/entrypoint.sh hack/test-cluster-image.sh`: passed (0 warnings, 0 errors)
  - `bash hack/test-cluster-image.sh`: passed (`ALL_TESTS_PASSED` across all Helm contract scenarios and mocked `entrypoint.sh` cases A–E)
  - `GOOS=linux go build ./...`: passed
  - `go test -count=1 ./internal/conf/... ./internal/classifier/... ./internal/k8s_watcher/... ./internal/node_watcher/... ./pkg/cache/... ./pkg/db/mongo/... ./pkg/net/util/... ./pkg/pod/...`: passed
  - Legacy reference checks (`! test -d cluster_image/latest`, `! grep -rn "PTS_BATCH_SIZE:" charts deploy cluster_image`, `! grep -rn "dinoallo" charts deploy cluster_image .github`, `! grep -rn "docker.io/user" Makefile`): passed (`LEGACY_CHECKS_OK`)
- **CI & Live Cluster**:
  - `TC-13` (GitHub Actions `CI` and `cluster-image-publish.yml` PR build) will be verified on the open PR.
  - `TC-14` (`sealos run` on a live cluster) is intentionally skipped per Owner Decision #5.
