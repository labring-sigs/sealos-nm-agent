# sealos-nm-agent

`sealos-nm-agent` collects traffic data and stores aggregated traffic records in MongoDB.

This project now provides two applications built from the same codebase:

- `sealos-nm-agent`: the main agent process
- `cleanup`: a standalone cleanup application intended to run as a Kubernetes `CronJob`

## Applications

### Agent

The agent is the long-running process that:

- watches traffic
- aggregates traffic records
- creates MongoDB collections when needed
- writes traffic data into MongoDB

### Cleanup

The cleanup application is a one-shot process that:

- connects to MongoDB
- checks whether cleanup is needed
- deletes expired traffic records from general collections
- exits after the cleanup run finishes

This application is intended to be scheduled externally, for example by Kubernetes `CronJob`.

## Collection mode

The traffic store supports two MongoDB collection modes:

- **time series collections**
- **general collections**

### Default behavior

By default, the agent automatically detects whether the target MongoDB deployment supports time series collections.

- If MongoDB supports time series collections, the agent will create and use time series collections.
- If MongoDB does not support time series collections, the agent will fall back to general collections.

You do not need to configure a mode explicitly for the common case.

### Force general collections

If you want to always use general collections, set:

```/dev/null/env.txt#L1-1
TS_FORCE_GENERAL_COLL=true
```

When this flag is enabled, the agent will not use time series collections even if MongoDB supports them.

## Retention and expiration

Traffic retention is controlled by:

```/dev/null/env.txt#L1-1
TS_DB_EXPIRE_AFTER=36h
```

How this value is used depends on the collection mode.

### When using time series collections

`TS_DB_EXPIRE_AFTER` is applied as the collection-level expiration window.

MongoDB handles expiration automatically.

### When using general collections

`TS_DB_EXPIRE_AFTER` is used by the cleanup application to determine which traffic records are expired.

Expired records are deleted by the standalone cleanup job.

## Cleanup CronJob

The cleanup application is designed to run separately from the agent.

A Kubernetes `CronJob` manifest is provided at:

```/dev/null/path.txt#L1-1
deploy/manifests/cleanup_cronjob.yaml
```

Use this when you are storing traffic in general collections.

### When cleanup is needed

Cleanup is needed when:

- `TS_FORCE_GENERAL_COLL=true`, or
- MongoDB does not support time series collections and the agent falls back to general collections

### When cleanup is not needed

Cleanup is not needed when:

- MongoDB supports time series collections, and
- `TS_FORCE_GENERAL_COLL` is not enabled

In that case, MongoDB handles expiration automatically through time series collection settings.

## Configuration summary

### Required database settings

```/dev/null/env.txt#L1-3
DB_ENABLED=true
DB_URI=<mongo-uri>
DB_NAME=<mongo-db-name>
```

### Traffic store settings

```/dev/null/env.txt#L1-5
TS_POD_TRAFFIC_COLL=traffic
TS_HOST_TRAFFIC_COLL=host_traffic
TS_DB_EXPIRE_AFTER=36h
TS_FORCE_GENERAL_COLL=false
TS_FLUSH_TIMEOUT=5s
```

### Gateway accounting settings

Pod-network gateway pods (e.g. a Higress gateway or a DevBox sshgate) are
matched with `CLS_GATEWAY_PODS`, a single YAML or JSON list. Rules are OR-ed;
`namespace` and `labels` within a rule are AND-ed. Outbound traffic sent to a
matched pod IP is accounted when the matching rule accepts it:
`requireExposedPort` (default true) gates accounting on the source port being
exposed through a Kubernetes Ingress, and `srcPorts` restricts accounting to
responses from these source ports.

Leaving the variable unset, empty, or whitespace-only keeps the built-in
defaults; an explicit `[]` disables gateway accounting.

```yaml
CLS_GATEWAY_PODS: |-
  - namespace: higress-system
    labels:
      app: higress-gateway
  - namespace: devbox-system
    labels:
      app.kubernetes.io/name: sshgate
    requireExposedPort: false
    srcPorts:
      - 22
```

## Deployment model

> 📘 **中文使用文档 / Cluster Image & Helm Guide**: [docs/cluster-image.zh-CN.md](docs/cluster-image.zh-CN.md)

You can deploy `sealos-nm-agent` using:

- **Sealos Cluster Image (recommended)**: `sealos run ghcr.io/labring-sigs/sealos-nm-agent-cluster:latest` (persists user-tunable settings to `/root/.sealos/cloud/values/default/sealos-nm-agent/nm-agent-values.yaml`, or `$HOME/.sealos/sealos-nm-agent/nm-agent-values.yaml` when non-writable, so edits survive upgrades; see [docs/cluster-image.zh-CN.md](docs/cluster-image.zh-CN.md))
- **Helm Chart**: `helm upgrade -i nm-agent ./deploy/charts/sealos-nm-agent -n sealos-system --create-namespace --set db.uri="<mongo-uri>"` (or `--set db.existingSecret=<secret-name>`)
- **Raw Kubernetes manifests** in `deploy/manifests/` (`sealos-system` namespace, image `ghcr.io/labring-sigs/sealos-nm-agent:latest`)

A typical Kubernetes deployment uses:

- a `DaemonSet` for the main agent
- a `CronJob` for cleanup

The provided manifests are:

```/dev/null/path.txt#L1-5
deploy/manifests/configmap_agent_env.yaml
deploy/manifests/configmap_nm_agent_config.yaml
deploy/manifests/secret_db.yaml.example
deploy/manifests/daemonset_deploy.yaml
deploy/manifests/cleanup_cronjob.yaml
```

### Host traffic mode

Host traffic collection is disabled by default (`ENABLE_HOST_TRAFFIC=false`). In that mode the agent runs in its pod network namespace, and the provided manifests carry nothing host-specific: no `hostPID`, no extra volumes, no extra capabilities.

To enable host traffic, set `ENABLE_HOST_TRAFFIC=true` and add the pieces below to the DaemonSet. They give the agent access to the host network namespace without `hostNetwork`:

1. An init container bind-mounts the host netns file to a real file under `/run/netns`, the directory the agent already watches. Opening a bind-mounted nsfs file needs no privileges beyond the agent's own; the ptrace gate of the kernel only guards the procfs magic symlinks. The privileged step therefore stays in a container that runs once and exits.
2. `HOST_NETNS_PATH=/run/netns/host-netns` (also the built-in default) tells the agent where that mount lives.

```yaml
spec:
  template:
    metadata:
      annotations:
        # only the init container runs unconfined; the agent keeps the
        # default containerd AppArmor profile
        container.apparmor.security.beta.kubernetes.io/host-netns: unconfined
    spec:
      initContainers:
      - name: host-netns
        image: ubuntu:24.04 # needs nsenter/mountpoint from util-linux
        command:
        - sh
        - -c
        - |
          nsenter --mount=/host/proc/1/ns/mnt -- sh -c '
            mountpoint -q /run/netns/host-netns || {
              touch /run/netns/host-netns
              mount --bind /proc/1/ns/net /run/netns/host-netns
            }
          ' && echo "host netns bind mount ready"
        securityContext:
          capabilities:
            add: [SYS_ADMIN, SYS_CHROOT, SYS_PTRACE]
            drop: [ALL]
        volumeMounts:
        - name: host-proc
          mountPath: /host/proc
          readOnly: true
      containers:
      - name: sealos-nm-agent
        env:
        - name: HOST_NETNS_PATH
          value: /run/netns/host-netns
        # capabilities stay BPF, NET_ADMIN, SYS_ADMIN, SYS_RESOURCE
      volumes:
      - name: host-proc
        hostPath:
          path: /proc
          type: Directory
```

Why the pieces look the way they do: a `hostPath` mount of `/proc/1/ns/net` does not work on containerd at all (the runtime fails to resolve the nsfs symlink while generating the container spec, [containerd#4285](https://github.com/containerd/containerd/issues/4285)). Entering the host mount namespace with `nsenter` and bind-mounting the file there turns it into a plain file that every container can open. The init container needs `SYS_PTRACE` and the `unconfined` profile because opening `/proc/1/ns/mnt` through the pod's procfs is ptrace-gated; `hostPID` is not needed since the host `/proc` arrives as a hostPath mount. The mount is idempotent and survives agent restarts; it pins the netns of host init, which never goes away, so no cleanup is required (a node reboot clears it, the next init run recreates it).

Host traffic is collected by a legacy `clsact` tc filter on each host device. On kernels where a `tcx` program already occupies the device's egress hook — Cilium attaches `cil_to_netdev` that way — the kernel runs the tcx chain first, and once a tcx program returns a verdict the legacy filter never executes, so no host traffic is recorded. Verified on a Cilium 1.15 cluster (kernel 6.8): the filter attaches without error but its run count stays zero, while the same program on pod devices collects normally. Environments that attach host devices with legacy tc only are unaffected; collecting there would require attaching the host programs through tcx as well.

### Required capabilities

The provided manifests drop all capabilities and add back only what the agent needs:

- `BPF`: load BPF programs and create maps
- `NET_ADMIN`: manage tc qdiscs and filters
- `SYS_ADMIN`: enter the target network namespaces with `setns(2)` (required for both host and pod traffic)
- `SYS_RESOURCE`: raise `RLIMIT_MEMLOCK` on kernels older than 5.11

The optional init container from the host traffic section runs once with `SYS_ADMIN`, `SYS_CHROOT` and `SYS_PTRACE` and leaves the main container untouched.

No `hostNetwork` is required.

## Image layout

The main container image contains two binaries:

```/dev/null/path.txt#L1-2
/app/sealos-nm-agent
/app/cleanup
```

The default image entrypoint runs the agent.

The cleanup `CronJob` overrides the command and runs:

```/dev/null/path.txt#L1-1
/app/cleanup
```

## Deprecated configuration

The old `TS_USE_TIME_SERIES_COLL` parameter is deprecated and no longer used.

Use automatic detection by default, or set `TS_FORCE_GENERAL_COLL=true` if you need to force general collections.