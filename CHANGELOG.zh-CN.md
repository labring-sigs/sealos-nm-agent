# 更新日志

[English](./CHANGELOG.md)

本项目的所有重要变更都将记录在此文件中。

## 2026-12-09

### feat / 新增功能

- **helm**：新增 `charts/sealos-nm-agent/` Helm Chart，默认命名空间 `sealos-system`，支持 `ConfigMap/agent-env` checksum 滚动更新、`Secret/nm-db-conn-credential`（含 `db.existingSecret` 复用）、`ConfigMap/nm-agent-config`（`sealosConfig.createNmAgentConfig`）、`hostTraffic.enabled` 条件渲染（`host-netns` initContainer、AppArmor 注解与 `/proc` 挂载）以及 `CronJob/sealos-nm-cleanup`。
- **cluster-image**：新增 `cluster_image/Kubefile` 与 `cluster_image/entrypoint.sh`，支持按“显式 ENV > Sealos 自动探测 > 默认值”解析参数、Cilium eBPF/ringbuf 检查与 `FORCE_INSTALL` 覆盖、Sealos Cloud 自定义 values 叠加以及幂等 `helm upgrade --install`。
- **ci**：新增 `.github/workflows/cluster-image-publish.yml` 流水线，支持 PR 校验（Helm/ShellCheck/入口脚本单测与多架构本地构建而不推送）及在 `main`、`v*` 标签与 `workflow_dispatch` 时构建并推送多架构（`linux/amd64`、`linux/arm64`）集群镜像至 `ghcr.io/labring-sigs/sealos-nm-agent-cluster`。
- **docs**：新增中文使用文档（`docs/cluster-image.zh-CN.md`）、测试计划与报告（`docs/testing/cluster-image.md`），并在 `README.md` 中补充集群镜像与 Helm 部署入口。

### fix / 问题修复

- **config**：修复历史环境变量键名拼写错误 `PTS_BATCH_SIZE` -> `TS_BATCH_SIZE`（默认 `"10000"`），并将 `agent-env` 键名（`TS_FORCE_GENERAL_COLL`、`TS_DB_EXPIRE_AFTER`、`CLS_GATEWAY_PODS` 等）与 `internal/conf/conf.go` 完全对齐。
- **deploy**：重构 `deploy/daemonset_deploy.yaml` 与 `deploy/cleanup_cronjob.yaml`，统一命名空间为 `sealos-system`、镜像为 `ghcr.io/labring-sigs/sealos-nm-agent:latest` 并修正 `cilium.io` RBAC 分组；补全 `deploy/configmap_agent_env.yaml`、`deploy/configmap_nm_agent_config.yaml` 与 `deploy/secret_db.yaml.example`。
- **build**：将 `Makefile` 默认 `PUBLIC_REPO` 更新为 `ghcr.io/labring-sigs`，移除指向不存在目录 `deploy/kustomize/` 的失效 `predeploy` 目标，并补充 `helm-lint`、`helm-template`、`shellcheck` 与 `cluster-image-build` 目标。

### chore / 构建与清理

- **cluster-image**：彻底移除遗留目录 `cluster_image/latest/` 的旧模板与脚本，并在 `.gitignore` 中忽略集群镜像构建临时目录 `cluster_image/charts/` 与 `cluster_image/registry/`。
