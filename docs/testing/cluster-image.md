# Cluster Image & Helm Chart Test Plan and Report

## 1. Test Scope

- **Helm Chart (`deploy/charts/sealos-nm-agent/`)**: schema, lint (both `db.uri` and `db.existingSecret` modes), negative validation when both `db.uri` and `db.existingSecret` are empty, multi-scenario template rendering, environment variable alignment with `internal/conf/conf.go`, `nm-agent-config` rendering gate, and `agent.enableHostTraffic` / `cleanup` toggles.
- **Cluster Image (`deploy/Kubefile`, `deploy/entrypoint.sh`)**: `shellcheck` static analysis, mocked integration tests for parameter priority (`explicit ENV > Sealos auto-detection > fallback defaults`), `DB_URI`/`MONGO_URI`/`DB_SECRET`/`sealos-config` resolution and missing-DB failure handling, Cilium eBPF/ringbuf gate & `FORCE_INSTALL` override, multi-NIC handling, and default `nm-agent` release name in `sealos-system`.
- **Directory Consolidation & Manifests (`deploy/manifests/`, `Makefile`)**: complete removal of root `charts/` and `cluster_image/`, standalone manifests moved to `deploy/manifests/` (`sealos-system` & `ghcr.io/labring-sigs/sealos-nm-agent:latest`), removal of `PTS_BATCH_SIZE` typo, and working `Makefile` targets (`helm-lint`, `helm-template`, `shellcheck`).
- **GitHub Actions (`.github/workflows/cluster-image-publish.yml`)**: PR validation (lint, mocked entrypoint tests, multi-arch `sealos registry save` + `sealos --storage-driver vfs build` from `deploy/` context without pushing) and existing `CI` workflow.
- **Out of Scope (Owner Decision)**: Live cluster deployment (`sealos run` on an active Kubernetes/Sealos cluster) is explicitly deferred to the Owner.

## 2. Preconditions

- Local environment: macOS with `helm` (`v3.16.2`), `bash`, `shellcheck` (`0.12.0`), `go`.
- CI environment: GitHub Actions `ubuntu-24.04` (`amd64`) and `ubuntu-24.04-arm` (`arm64`) with `helm`, `sealos`, `shellcheck`.

## 3. Test Cases

| ID | Category | Test Case | Steps | Expected Result | Status |
| :--- | :--- | :--- | :--- | :--- | :--- |
| TC-01 | Legacy & Repo | Directory consolidation & legacy check | Verify root `charts/` and `cluster_image/` do not exist; verify `deploy/manifests/` contains the 5 manifests; grep for `PTS_BATCH_SIZE:`, `dinoallo`, `docker.io/user` | Root `charts/` and `cluster_image/` absent; no `PTS_BATCH_SIZE:`, no `dinoallo` in `deploy/` or `.github/`, no `docker.io/user` in `Makefile` | Passed |
| TC-02 | Helm | Chart lint (`db.uri` & `db.existingSecret`) | Run `make helm-lint` (`helm lint deploy/charts/sealos-nm-agent --set db.uri=...` and `--set db.existingSecret=...`) | Both lint runs pass (`1 chart(s) linted, 0 chart(s) failed`) | Passed |
| TC-03 | Helm | Negative test: empty DB config | Run `helm template sealos-nm-agent deploy/charts/sealos-nm-agent -n sealos-system` with both `db.uri` and `db.existingSecret` empty | Fails rendering with `Either db.uri or db.existingSecret must be set` | Passed |
| TC-04 | Helm | `db.uri` default template rendering | Run `helm template sealos-nm-agent deploy/charts/sealos-nm-agent -n sealos-system --set db.uri=...` | Renders `ServiceAccount`, `ClusterRole`, `ClusterRoleBinding`, `Secret/nm-db-conn-credential`, `ConfigMap/agent-env`, `ConfigMap/nm-agent-config` (ns `sealos-system` with `MONGO_URI`), `DaemonSet`, `CronJob`; `TS_BATCH_SIZE="10000"`, `ENABLE_HOST_TRAFFIC="false"`; no `Namespace`, `host-netns`, `ubuntu:24.04`, `host-proc`, or `HOST_NETNS_PATH` | Passed |
| TC-05 | Helm | `agent.enableHostTraffic=true` rendering | Render with `--set db.uri=... --set agent.enableHostTraffic=true` | `ENABLE_HOST_TRAFFIC="true"` rendered in `ConfigMap/agent-env`; DaemonSet matches `deploy/manifests/daemonset_deploy.yaml` without `host-netns` initContainer, `ubuntu:24.04`, AppArmor annotation, `HOST_NETNS_PATH`, or `host-proc` volume | Passed |
| TC-06 | Helm | `db.existingSecret` & `cleanup.enabled=false` & custom namespace | Render with `-n custom-ns --set cleanup.enabled=false --set db.existingSecret=my-existing-secret --set "agent.hostDevs=ens4\,ens8"` | `CronJob` omitted, `Secret` omitted and `secretKeyRef` points to `my-existing-secret`, `nm-agent-config` omitted (`db.uri` empty), resources rendered in `namespace: custom-ns`, no `Namespace` resource rendered | Passed |
| TC-07 | Helm | `sealosConfig.createNmAgentConfig=false` & `gatewayPods` | Render with `sealosConfig.createNmAgentConfig=false` and slice YAML values for `agent.hostDevs` and `agent.gatewayPods` | `Secret` rendered, `nm-agent-config` omitted, `HDW_HOST_DEVS: "ens4,ens8"` and `CLS_GATEWAY_PODS` rendered accurately | Passed |
| TC-08 | Script | `shellcheck` on `deploy/entrypoint.sh` & `hack/test-cluster-image.sh` | Run `make shellcheck` | 0 warnings, 0 errors | Passed |
| TC-09 | Script | Non-Sealos K8s fallback & `ip` detection | Run `deploy/entrypoint.sh` without `tools.sh`, with mocked `ip`, `kubectl`, `helm`, `DB_URI=...` | Skips `tools.sh` cleanly, detects `NODE_CIDR` (`10.10.0.15/24`) via `ip`, defaults `HOST_DEVS=eth0`, `POD_CIDR=10.0.0.0/10`, invokes `helm upgrade -i nm-agent ... -n sealos-system --create-namespace` | Passed |
| TC-10 | Script | Sealos auto-detection + overlay | Run `deploy/entrypoint.sh` with mocked `tools.sh`, `sealos-config` ConfigMap, and `sealos-nm-agent.yaml` overlay | Reads `HOST_DEVS` (`bond0,eth1`), `POD_CIDR` (`100.64.0.0/12`) from `tools.sh`, `DB_URI` from `sealos-config`, passes overlay `-f` (`TS_BATCH_SIZE="25000"`) | Passed |
| TC-11 | Script | Explicit ENV precedence & multi-NIC | Run `deploy/entrypoint.sh` with Sealos mocks AND explicit `MONGO_URI`, `HOST_DEVS=ens4,ens8`, `NODE_CIDR`, `POD_CIDR`, `TS_BATCH_SIZE=50000`, `ENABLE_HOST_TRAFFIC=true`, `DEBUG_ENABLED=true`, `CLEANUP_ENABLED=false` | Explicit ENV overrides Sealos values & overlay; `HDW_HOST_DEVS` preserves `ens4,ens8`; `ENABLE_HOST_TRAFFIC="true"` set via `agent.enableHostTraffic` without injecting `host-netns` or `ubuntu:24.04` | Passed |
| TC-12 | Script | `DB_SECRET` mode without `DB_URI` | Run `deploy/entrypoint.sh` with `DB_SECRET=precreated-mongo-secret` and no `DB_URI` / `sealos-config` | Uses `db.existingSecret=precreated-mongo-secret`, skips creating `Secret` and `nm-agent-config` | Passed |
| TC-13 | Script | Cilium `ebpf=false` / `ringbuf=false` gate | Run with `.global.network.cilium.ebpf=false` (and existing `nm-agent` release), then repeat with `FORCE_INSTALL=true` | Without override: uninstalls existing `nm-agent` release and exits 0 without installing; with `FORCE_INSTALL=true`: proceeds with `helm upgrade -i` | Passed |
| TC-14 | Script | Missing `DB_URI` and `DB_SECRET` failure | Run without `DB_URI`, `MONGO_URI`, `DB_SECRET`, or `sealos-config` | Exits non-zero with `both DB_URI (or MONGO_URI) and DB_SECRET are empty` | Passed |
| TC-15 | CI / Cluster Image | PR cluster image multi-arch build | Trigger `cluster-image-publish.yml` via PR | `amd64` and `arm64` jobs complete `helm lint`, `shellcheck`, entrypoint tests, `sealos registry save`, and `sealos --storage-driver vfs build` from `deploy/` without pushing tags | Pending CI |
| TC-16 | Live Cluster | `sealos run` on real K8s/Sealos cluster | Deferred | **Skipped (per Owner Decision)** — to be verified by Owner on target cluster | Skipped |

## 4. Execution Results

- **Local verification date**: `2026-12-09`
- **Commands executed**:
  - `make helm-lint`: passed (`1 chart(s) linted, 0 chart(s) failed` for both `db.uri` and `db.existingSecret`)
  - `make helm-template`: passed
  - `make shellcheck`: passed (0 warnings, 0 errors on `deploy/entrypoint.sh` and `hack/test-cluster-image.sh`)
  - `bash hack/test-cluster-image.sh`: passed (`ALL_TESTS_PASSED` across Helm contract/negative scenarios and mocked `deploy/entrypoint.sh` cases A–F)
  - `GOOS=linux go build ./...`: passed
  - `go test -count=1 ./internal/conf/... ./internal/classifier/... ./internal/k8s_watcher/... ./internal/node_watcher/... ./pkg/cache/... ./pkg/db/mongo/... ./pkg/net/util/... ./pkg/pod/...`: passed (all 8 packages `ok`)
  - Directory & legacy reference checks (`! test -e charts && ! test -e cluster_image && ! grep -rn "PTS_BATCH_SIZE:" deploy .github && ! grep -rn "dinoallo" deploy .github && ! grep -rn "docker.io/user" Makefile`): passed (`ALL_LOCAL_CHECKS_OK`)
- **CI & Live Cluster**:
  - `TC-15` (GitHub Actions `CI` and `cluster-image-publish.yml` PR build) will be verified on PR #6 after pushing.
  - `TC-16` (`sealos run` on a live cluster) is intentionally skipped per Owner Decision.
