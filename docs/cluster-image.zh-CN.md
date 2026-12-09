# sealos-nm-agent 集群镜像与 Helm 部署使用文档

本文档说明如何通过 Sealos 集群镜像（`ghcr.io/labring-sigs/sealos-nm-agent-cluster`）、Helm Chart（`deploy/charts/sealos-nm-agent`）或原生 Kubernetes 清单（`deploy/manifests/`）部署和运维 `sealos-nm-agent`。

## 前置条件

- Kubernetes 集群（推荐内核 >= 5.8 且支持 BPF RingBuf；如使用 Sealos 集群，需确认 Cilium eBPF 与 RingBuf 未被禁用）。
- 已安装 `sealos` CLI（集群镜像方式）或 `helm` v3 / `kubectl`（Helm 或原生清单方式）。
- 已准备可用的 MongoDB 实例与连接 URI（`DB_URI`），或已在目标命名空间中预先创建包含 `db_uri` 与 `db_name` 键的 Kubernetes Secret（`DB_SECRET` / `db.existingSecret`）。
- 操作命令均在项目根目录（`sealos-nm-agent/`）或可访问目标集群的控制节点执行。

## 一、使用 Sealos 集群镜像部署（推荐）

集群镜像（基于 `deploy/Kubefile` 与 `deploy/entrypoint.sh` 构建）已内置离线 Helm Chart 与多架构容器镜像（`linux/amd64`、`linux/arm64`），支持 Sealos 集群自动探测与通用 Kubernetes 集群安装。

### 1. 在 Sealos 集群中安装

在控制节点执行以下命令（若集群内 `sealos-system/sealos-config` ConfigMap 已配置 `databaseNmAgentMongodbURI`，可省略 `-e DB_URI`）：

```bash
sealos run ghcr.io/labring-sigs/sealos-nm-agent-cluster:latest
```

如需指定版本（例如 `v0.1.4`）或覆盖部分参数：

```bash
sealos run ghcr.io/labring-sigs/sealos-nm-agent-cluster:v0.1.4 \
  -e HOST_DEVS="ens4,ens8" \
  -e ENABLE_HOST_TRAFFIC="false"
```

### 2. 在通用 Kubernetes 集群中安装

非 Sealos 环境（不存在 `/root/.sealos/cloud/scripts/tools.sh`）可直接显式传入 `DB_URI` 或已有 Secret 名称 `DB_SECRET`（二选一必填）：

```bash
sealos run ghcr.io/labring-sigs/sealos-nm-agent-cluster:latest \
  -e DB_URI="mongodb://<user>:<password>@<host>:27017/?authSource=admin" \
  -e DB_NAME="sealos-networkmanager" \
  -e HOST_DEVS="eth0" \
  -e POD_CIDR="10.0.0.0/10"
```

使用已有 Secret 部署：

```bash
sealos run ghcr.io/labring-sigs/sealos-nm-agent-cluster:latest \
  -e DB_SECRET="nm-db-conn-credential"
```

### 3. 预期结果

安装完成后检查资源与日志：

```bash
kubectl get ds,cronjob,cm,secret -n sealos-system | grep -E 'nm-agent|agent-env|nm-agent-config|nm-db-conn-credential'
kubectl logs -n sealos-system -l app.kubernetes.io/instance=nm-agent --tail=50
```

预期可看到：
- `DaemonSet/nm-agent-sealos-nm-agent` 在各节点处于 `Ready` 状态；
- `CronJob/nm-agent-sealos-nm-agent-cleanup` 已创建（除非设置了 `CLEANUP_ENABLED=false`）；
- `ConfigMap/agent-env`、`Secret/nm-db-conn-credential`（或通过 `DB_SECRET` 指定的已有 Secret）以及 `ConfigMap/nm-agent-config`（当提供 `DB_URI` 时生成，供 Sealos Cloud `resources-controller` / `account-controller` 读取）已就绪。

### 4. 集群镜像环境变量说明

解析优先级为：**显式环境变量（`-e`） > Sealos 自动探测（`tools.sh` / `ip route` / `sealos-config`） > 内置默认值**。

| 环境变量 | 默认值 / 自动探测来源 | 说明 |
| :--- | :--- | :--- |
| `NAMESPACE` | `sealos-system` | Helm Release 安装命名空间 |
| `RELEASE_NAME` | `nm-agent` | Helm Release 名称 |
| `DB_URI`（或 `MONGO_URI`） | `sealos-system/sealos-config` 的 `.data.databaseNmAgentMongodbURI` | MongoDB 连接 URI；当 `DB_SECRET` 为空且 URI 仍为空时将报错退出 |
| `DB_SECRET` | 空 | 复用已有数据库 Secret 名称（需包含 `db_uri` 与 `db_name` 键）；与 `DB_URI` 二选一 |
| `DB_NAME` | `sealos-networkmanager` | MongoDB 数据库名称 |
| `HOST_DEVS` | `tools.sh` `.global.network.cilium.interface`，兜底 `eth0` | 内网/宿主机网卡列表，多网卡用逗号分隔（如 `ens4,ens8`） |
| `NODE_CIDR` | `ip route show default \| grep -v cilium_host` 对应网卡 IP 网段 | 节点 CIDR 列表（`CLS_NODE_CIDR_LIST`） |
| `POD_CIDR` | `tools.sh` `.global.cluster.podCIDR`，兜底 `10.0.0.0/10` | Pod CIDR 列表（`CLS_POD_CIDR_LIST`） |
| `ENABLE_HOST_TRAFFIC` | `false` | 控制 `agent-env` 中的 `ENABLE_HOST_TRAFFIC`（仅透传环境变量，不注入额外 `initContainer`） |
| `TS_BATCH_SIZE` | `10000` | 单批写入数据库的流量记录数 |
| `TS_FORCE_GENERAL_COLL` | `false` | 设为 `true` 时强制使用普通集合而非时序集合 |
| `TS_DB_EXPIRE_AFTER` | `36h` | 流量数据过期窗口（时序集合 TTL 或 CronJob 清理窗口） |
| `DEBUG_ENABLED` | `false` | 是否开启调试与 pprof 服务 |
| `CLEANUP_ENABLED` | `true` | 是否部署清理 `CronJob` |
| `FORCE_INSTALL` | `false` | 在 Sealos 集群中当 Cilium `ebpf`/`ringbuf` 为 `false` 时，默认跳过并清理旧 Release；设为 `true` 可强制安装 |
| `HELM_EXTRA_ARGS` | 空 | 追加传递给 `helm upgrade -i` 的额外参数 |

> [!NOTE]
> 在 Sealos 环境下，若 `/root/.sealos/cloud/values/default/nm-agent.yaml`（或 `.yml` / `sealos-nm-agent.yaml` / `.yml`）存在，安装脚本会自动将其作为自定义覆盖层加载；通过 `-e` 传入的参数仍保持最高优先级。

## 二、使用 Helm Chart 部署

Chart 强制校验 `db.uri` 与 `db.existingSecret` **二选一必填**（不允许渲染空 `Secret`）。在项目根目录执行：

```bash
helm upgrade -i nm-agent ./deploy/charts/sealos-nm-agent \
  -n sealos-system \
  --create-namespace \
  --set db.uri="mongodb://<user>:<password>@<host>:27017/?authSource=admin" \
  --set "agent.hostDevs=ens4\,ens8"
```

复用已有 Secret 部署：

```bash
helm upgrade -i nm-agent ./deploy/charts/sealos-nm-agent \
  -n sealos-system \
  --create-namespace \
  --set db.existingSecret=nm-db-conn-credential
```

常用 Chart 参数见 [deploy/charts/sealos-nm-agent/values.yaml](../deploy/charts/sealos-nm-agent/values.yaml)：

- `db.uri` / `db.existingSecret`（二选一必填）：未设置 `db.existingSecret` 时，`db.uri` 不能为空并自动生成 `Secret/nm-db-conn-credential`；设置 `db.existingSecret` 时直接复用已有 Secret（需包含 `db_uri`、`db_name` 键），不再渲染 `Secret`。
- `db.name`（默认 `sealos-networkmanager`）：写入新生成 Secret 的默认数据库名称。
- `sealosConfig.createNmAgentConfig`（默认 `true`）：当 `db.uri` 非空且此项为 `true` 时，在 `sealosConfig.namespace`（默认 `sealos-system`）创建 `ConfigMap/nm-agent-config`（含 `MONGO_URI`）。
- `agent.enableHostTraffic`（默认 `false`）：控制 `ConfigMap/agent-env` 中的 `ENABLE_HOST_TRAFFIC` 键值（严格按原 `DaemonSet` 逻辑，不额外注入 `initContainer`）。
- `cleanup.enabled`（默认 `true`）：控制是否渲染清理 `CronJob`。

## 三、使用原生 Kubernetes 清单部署

`deploy/manifests/` 目录提供可直接调整并 `kubectl apply` 的清单：

1. [deploy/manifests/secret_db.yaml.example](../deploy/manifests/secret_db.yaml.example)：复制为 `secret_db.yaml` 并填入真实 MongoDB 连接串后应用。
2. [deploy/manifests/configmap_agent_env.yaml](../deploy/manifests/configmap_agent_env.yaml)：配置节点/Pod 网段、网卡与 `TS_*` 参数后应用。
3. [deploy/manifests/configmap_nm_agent_config.yaml](../deploy/manifests/configmap_nm_agent_config.yaml)：如需对接 Sealos Cloud，填入 `MONGO_URI` 后应用。
4. [deploy/manifests/daemonset_deploy.yaml](../deploy/manifests/daemonset_deploy.yaml) 与 [deploy/manifests/cleanup_cronjob.yaml](../deploy/manifests/cleanup_cronjob.yaml)：均默认部署至 `sealos-system` 并使用 `ghcr.io/labring-sigs/sealos-nm-agent:latest`。

## 四、迁移与排查说明

### 1. `PTS_BATCH_SIZE` 迁移为 `TS_BATCH_SIZE`

历史旧版清单中存在环境变量键名拼写错误 `PTS_BATCH_SIZE`，而程序实际读取的是 `TS_BATCH_SIZE`（对应 `TrafficStoreConfig.BatchSize`，前缀 `TS_`）。新版 Helm Chart、集群镜像及 `deploy/manifests/configmap_agent_env.yaml` 已统一修正为 `TS_BATCH_SIZE`（默认 `"10000"`）。

如果你是从旧版手工清单升级，请检查集群中的 `ConfigMap/agent-env`：将 `PTS_BATCH_SIZE` 替换为 `TS_BATCH_SIZE`，并重启 `DaemonSet` Pod。

### 2. Sealos 集群跳过安装排查

若在 Sealos 集群执行 `sealos run` 后看到：

`Notice: Cilium eBPF (...) or ringbuf (...) is disabled; skipping sealos-nm-agent installation`

说明当前节点的 Sealos 全局配置将 `.global.network.cilium.ebpf` 或 `.global.network.cilium.ringbuf` 显式设为了 `false`。请先升级内核并启用 Cilium eBPF/RingBuf，或在确认内核支持后通过 `-e FORCE_INSTALL=true` 强制部署。

### 3. 本地构建与校验命令

在项目根目录可执行：

```bash
make helm-lint
make helm-template
make shellcheck
bash hack/test-cluster-image.sh
```
