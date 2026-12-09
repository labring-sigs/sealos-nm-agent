# 更新日志

[English](./CHANGELOG.md)

本项目的所有重要变更都将记录在此文件中。

## 2026-12-09

### feat / 新增功能

- **helm**：新增 `deploy/charts/sealos-nm-agent/` Helm Chart，支持 `ConfigMap/agent-env` checksum 滚动更新（`ENABLE_HOST_TRAFFIC` 通过 `agent.enableHostTraffic` 控制，默认 `"false"`）、数据库凭证二选一必填校验（通过 `db.uri` 生成 `Secret/nm-db-conn-credential` 或通过 `db.existingSecret` 复用已有 Secret，二者皆空时中止渲染）、`db.uri` 非空时固定渲染 `sealos-system/nm-agent-config`（`MONGO_URI`）、用户级默认模板 `nm-agent-values.yaml` 以及清理 `CronJob`。
- **cluster-image**：新增 `deploy/Kubefile`（精简保留 `DB_URI`/`DB_SECRET` 环境变量入口）与 `deploy/entrypoint.sh`，支持按“显式 ENV > 持久化 `nm-agent-values.yaml` / Sealos 覆盖层 > Sealos 自动探测 > 默认值”叠加配置、用户级 `nm-agent-values.yaml` 首次落盘与升级保留（Sealos 环境调用 `helm_default_values`，非 Sealos 或不可写时回退至 `$HOME/.sealos/sealos-nm-agent/nm-agent-values.yaml`）、Cilium eBPF/ringbuf 检查与 `FORCE_INSTALL` 覆盖以及幂等执行 `helm upgrade -i nm-agent -n sealos-system --create-namespace`。
- **ci**：新增 `.github/workflows/cluster-image-publish.yml` 流水线，支持 PR 校验（Helm/ShellCheck/入口脚本单测与基于 `deploy/` 上下文的多架构本地构建而不推送）及在 `main`、`v*` 标签与 `workflow_dispatch` 时构建并推送多架构（`linux/amd64`、`linux/arm64`）集群镜像至 `ghcr.io/labring-sigs/sealos-nm-agent-cluster`。
- **docs**：新增中文使用文档（`docs/cluster-image.zh-CN.md`）、测试计划与报告（`docs/testing/cluster-image.md`），并在 `README.md` 中补充集群镜像、Helm 与清单部署入口。

### fix / 问题修复

- **config**：修复历史环境变量键名拼写错误 `PTS_BATCH_SIZE` -> `TS_BATCH_SIZE`（默认 `"10000"`），并将 `agent-env` 键名（`TS_FORCE_GENERAL_COLL`、`TS_DB_EXPIRE_AFTER`、`CLS_GATEWAY_PODS` 等）与 `internal/conf/conf.go` 完全对齐。
- **deploy**：将原生独立清单收拢至 `deploy/manifests/`（`daemonset_deploy.yaml`、`cleanup_cronjob.yaml`、`configmap_agent_env.yaml`、`configmap_nm_agent_config.yaml`、`secret_db.yaml.example`），统一命名空间为 `sealos-system`、镜像为 `ghcr.io/labring-sigs/sealos-nm-agent:latest` 并修正 `cilium.io` RBAC 分组。
- **build**：将 `Makefile` 默认 `PUBLIC_REPO` 更新为 `ghcr.io/labring-sigs`，移除指向不存在目录 `deploy/kustomize/` 的失效 `predeploy` 目标，并补充指向 `deploy/` 的 `helm-lint`、`helm-template`、`shellcheck` 与 `cluster-image-build` 目标。

### chore / 构建与清理

- **cluster-image**：移除遗留 `cluster_image/latest/` 旧模板与脚本，将全部部署产物收拢至 `deploy/`（删除根目录 `charts/` 与 `cluster_image/`），并在 `.gitignore` 中忽略本地生成的 `deploy/registry/` 目录。
