# Changelog

[简体中文](./CHANGELOG.zh-CN.md)

All notable changes to this project will be documented in this file.

## 2026-12-09

### feat

- **helm**: add Helm chart at `charts/sealos-nm-agent/` supporting `sealos-system` default namespace, `ConfigMap/agent-env` checksum rollout, `Secret/nm-db-conn-credential` (with `db.existingSecret`), `ConfigMap/nm-agent-config` (`sealosConfig.createNmAgentConfig`), conditional `hostTraffic.enabled` (`host-netns` initContainer + AppArmor + `/proc`), and `CronJob/sealos-nm-cleanup`.
- **cluster-image**: add `cluster_image/Kubefile` and `cluster_image/entrypoint.sh` supporting priority resolution (`explicit ENV > Sealos auto-detection > fallback defaults`), Cilium eBPF/ringbuf gate with `FORCE_INSTALL` override, Sealos Cloud default values overlay, and idempotent `helm upgrade --install`.
- **ci**: add `.github/workflows/cluster-image-publish.yml` to validate charts/scripts on PRs and build/publish multi-arch (`linux/amd64`, `linux/arm64`) cluster images to `ghcr.io/labring-sigs/sealos-nm-agent-cluster` on `main`, `v*` tags, and `workflow_dispatch`.
- **docs**: add Chinese deployment guide (`docs/cluster-image.zh-CN.md`), test plan and report (`docs/testing/cluster-image.md`), and update `README.md` with cluster image and Helm entrypoints.

### fix

- **config**: fix legacy typo `PTS_BATCH_SIZE` to `TS_BATCH_SIZE` (default `"10000"`) and align `agent-env` keys (`TS_FORCE_GENERAL_COLL`, `TS_DB_EXPIRE_AFTER`, `CLS_GATEWAY_PODS`, etc.) with `internal/conf/conf.go`.
- **deploy**: refactor `deploy/daemonset_deploy.yaml` and `deploy/cleanup_cronjob.yaml` to use namespace `sealos-system`, image `ghcr.io/labring-sigs/sealos-nm-agent:latest`, and valid `cilium.io` RBAC group; add `deploy/configmap_agent_env.yaml`, `deploy/configmap_nm_agent_config.yaml`, and `deploy/secret_db.yaml.example`.
- **build**: update `Makefile` default `PUBLIC_REPO` to `ghcr.io/labring-sigs`, remove broken `predeploy` (`deploy/kustomize/`) target, and add `helm-lint`, `helm-template`, `shellcheck`, and `cluster-image-build` targets.

### chore

- **cluster-image**: remove legacy `cluster_image/latest/` templates and scripts, and ignore generated `cluster_image/charts/` and `cluster_image/registry/` directories in `.gitignore`.
