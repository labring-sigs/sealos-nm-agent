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
deploy/cleanup_cronjob.yaml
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

## Deployment model

A typical Kubernetes deployment uses:

- a `DaemonSet` for the main agent
- a `CronJob` for cleanup

The provided manifests are:

```/dev/null/path.txt#L1-2
deploy/daemonset_deploy.yaml
deploy/cleanup_cronjob.yaml
```

### Host traffic mode

Host traffic collection is disabled by default (`ENABLE_HOST_TRAFFIC=false`). In that mode the agent runs in its pod network namespace and does not require `hostNetwork`.

To enable host traffic, set `ENABLE_HOST_TRAFFIC=true`. The agent must then be able to reach the host network namespace. The provided manifests do three things for that:

1. `hostPID: true`, so `/proc/1` in the container is the host init process and `/proc/1/ns/net` names the host network namespace (`HOST_NETNS_PATH=/proc/1/ns/net`).
2. The container runs with the AppArmor profile `unconfined`. The default containerd profile (`cri-containerd.apparmor.d`) denies ptrace read access toward unconfined peers, and opening `/proc/<pid>/ns/net` needs ptrace read access.
3. `SYS_PTRACE` is granted. Even with the profile removed, an unprivileged capability set fails to open the namespace file.

Alternatives that do not work on containerd: a `hostPath` mount of `/proc/1/ns/net` (the runtime fails to generate the container spec for the nsfs symlink), a bind-mounted `/proc/1/ns` directory (the pod's PID namespace cannot open the files), and seccomp `Unconfined` alone. `privileged: true` also works but grants more than the three steps above.

`hostPID`, the AppArmor annotation and `SYS_PTRACE` are only exercised while host traffic is enabled; with `ENABLE_HOST_TRAFFIC=false` nothing reads `/proc/1`.

Host traffic is collected by a legacy `clsact` tc filter on each host device. On kernels where a `tcx` program already occupies the device's egress hook — Cilium attaches `cil_to_netdev` that way — the kernel does not execute the legacy filter, so no host traffic is recorded. Verified on a Cilium 1.15 cluster (kernel 6.8): the filter attaches without error but its run count stays zero, while the same program on pod devices collects normally. Environments that attach host devices with legacy tc only are unaffected.

### Required capabilities

The provided manifests drop all capabilities and add back only what the agent needs:

- `BPF`: load BPF programs and create maps
- `NET_ADMIN`: manage tc qdiscs and filters
- `SYS_ADMIN`: enter the target network namespaces with `setns(2)` (required for both host and pod traffic)
- `SYS_RESOURCE`: raise `RLIMIT_MEMLOCK` on kernels older than 5.11
- `SYS_PTRACE`: open `/proc/1/ns/net` for host traffic collection (see above)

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