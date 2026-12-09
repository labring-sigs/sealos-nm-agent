# Changelog

[简体中文](./CHANGELOG.zh-CN.md)

All notable changes to this project will be documented in this file.

## 2026-12-09

### feat

- **helm**: add Helm chart at `deploy/charts/sealos-nm-agent/` supporting `ConfigMap/agent-env` checksum rollout (`ENABLE_HOST_TRAFFIC` defaulting to `"false"` via `agent.enableHostTraffic`), required 2-choose-1 database credential configuration (`db.uri` generating `Secret/nm-db-conn-credential`, or `db.existingSecret`, failing rendering if both are empty), unconditional `sealos-system/nm-agent-config` (`MONGO_URI`) rendering whenever `db.uri` is non-empty, `nm-agent-values.yaml` user values template, and `CronJob` cleanup.
- **cluster-image**: add `deploy/Kubefile` (minimal `DB_URI`/`DB_SECRET` `ENV` surface) and `deploy/entrypoint.sh` supporting priority resolution (`explicit ENV > persisted nm-agent-values.yaml / Sealos overlay > Sealos auto-detection > fallback defaults`), persisted user-level `nm-agent-values.yaml` across upgrades (via `helm_default_values` in Sealos or fallback to `$HOME/.sealos/sealos-nm-agent/nm-agent-values.yaml`), Cilium eBPF/ringbuf gate with `FORCE_INSTALL` override, and idempotent `helm upgrade -i nm-agent -n sealos-system --create-namespace`.
- **ci**: add `.github/workflows/cluster-image-publish.yml` to validate charts/scripts on PRs and build/publish multi-arch (`linux/amd64`, `linux/arm64`) cluster images from `deploy/` to `ghcr.io/labring-sigs/sealos-nm-agent-cluster` on `main`, `v*` tags, and `workflow_dispatch`.
- **docs**: add Chinese deployment guide (`docs/cluster-image.zh-CN.md`), test plan and report (`docs/testing/cluster-image.md`), and update `README.md` with cluster image, Helm, and manifest entrypoints.

### fix

- **config**: fix legacy typo `PTS_BATCH_SIZE` to `TS_BATCH_SIZE` (default `"10000"`) and align `agent-env` keys (`TS_FORCE_GENERAL_COLL`, `TS_DB_EXPIRE_AFTER`, `CLS_GATEWAY_PODS`, etc.) with `internal/conf/conf.go`.
- **deploy**: consolidate standalone manifests into `deploy/manifests/` (`daemonset_deploy.yaml`, `cleanup_cronjob.yaml`, `configmap_agent_env.yaml`, `configmap_nm_agent_config.yaml`, `secret_db.yaml.example`) targeting namespace `sealos-system`, image `ghcr.io/labring-sigs/sealos-nm-agent:latest`, and valid `cilium.io` RBAC group.
- **build**: update `Makefile` default `PUBLIC_REPO` to `ghcr.io/labring-sigs`, remove broken `predeploy` (`deploy/kustomize/`) target, and add `helm-lint`, `helm-template`, `shellcheck`, and `cluster-image-build` targets pointing to `deploy/`.

### chore

- **cluster-image**: remove legacy `cluster_image/latest/` templates and scripts, consolidate all deployment assets into `deploy/` (no root `charts/` or `cluster_image/`), and ignore generated `deploy/registry/` in `.gitignore`.
