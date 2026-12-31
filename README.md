# IX device plugin for Kubernetes

The IX device plugin exposes Iluvatar CoreX GPUs to Kubernetes through the
[Kubernetes device plugin framework](https://kubernetes.io/docs/concepts/extend-kubernetes/compute-storage-net/device-plugins/).
It runs as a DaemonSet on GPU nodes and provides:

- GPU discovery and registration as `iluvatar.com/gpu`
- GPU health monitoring and device hot-plug handling
- GPU allocation to containers
- Multi-chip board splitting
- Time-slicing based GPU sharing
- Optional Volcano integration
- GPU reset support (**Experimental**)
- CDI-based device injection and configurable device list strategies
- Optional IX Feature Discovery for node labels and topology information

> [!WARNING]
> Feature maturity notice:
>
> - **GPU reset** (via `flags.reset_gpu`) is **Experimental**.



## Table of Contents

- [About](#about)
- [Prerequisites](#prerequisites)
- [Quick Start](#quick-start)
  - [Deploying the Device Plugin](#deploying-the-device-plugin)
  - [Verifying the Deployment](#verifying-the-deployment)
  - [Running a GPU Workload](#running-a-gpu-workload)
- [Configuring the Device Plugin](#configuring-the-device-plugin)
  - [Configuration File](#configuration-file)
  - [Configuration Options](#configuration-options)
  - [Command-Line Flags and Environment Variables](#command-line-flags-and-environment-variables)
  - [Splitting a Multi-Chip Board](#splitting-a-multi-chip-board)
  - [Sharing GPUs with Time-Slicing](#sharing-gpus-with-time-slicing)
  - [CDI and Device List Injection](#cdi-and-device-list-injection)
- [Deployment with Helm](#deployment-with-helm)
  - [Installing the Chart](#installing-the-chart)
  - [Common Chart Values](#common-chart-values)
  - [Deploying IX Feature Discovery](#deploying-ix-feature-discovery)
- [Building](#building)
  - [Building Binaries and an Image](#building-binaries-and-an-image)
  - [Publishing a Multi-Architecture Image](#publishing-a-multi-architecture-image)
  - [Publishing the Helm Chart](#publishing-the-helm-chart)
- [Testing](#testing)
  - [Unit Tests](#unit-tests)
  - [End-to-End Tests](#end-to-end-tests)
- [Changelog](#changelog)



## About

The plugin registers available Iluvatar CoreX GPU devices with kubelet and
advertises them as Kubernetes extended resources. Workloads request GPUs by
setting `resources.limits` for `iluvatar.com/gpu`.

The default configuration is mounted at `/ixconfig/ix-config`. Configuration is
loaded when the plugin starts; changing the ConfigMap requires restarting the
plugin pods.

## Prerequisites

GPU nodes must have:

- Iluvatar CoreX driver and userspace runtime installed and working (for example, `ixsmi` runs on the host)
- Kubernetes version 1.10 or later
- A container runtime configured for Iluvatar CoreX GPU workloads
- Access to the plugin image from every target node

Building from source additionally requires:

- Go 1.24.6 or a compatible version
- The CoreX SDK under `/usr/local/corex`
- Docker to build images
- Docker buildx to publish multi-architecture images



## Quick Start



### Deploying the Device Plugin

The static manifest is intended for basic deployment and evaluation. Update the
image in `deployment/static/ix-device-plugin.yaml` if the cluster cannot resolve
the default image name, then apply it:

```shell
kubectl apply -f deployment/static/ix-device-plugin.yaml
```

For Volcano integration, use the dedicated manifest:

```shell
kubectl apply -f deployment/static/ix-device-plugin-volcano.yaml
```

For configurable or production deployments, use the
[Helm chart](#deployment-with-helm).

### Verifying the Deployment

Wait for the DaemonSet and confirm that GPU capacity is advertised:

```shell
kubectl -n kube-system rollout status daemonset/iluvatar-device-plugin
kubectl get nodes -o custom-columns=NAME:.metadata.name,GPU:.status.capacity.iluvatar\\.com/gpu
```

To inspect plugin logs:

```shell
kubectl -n kube-system logs daemonset/iluvatar-device-plugin
```



### Running a GPU Workload

The following Pod requests one GPU:

```shell
cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: Pod
metadata:
  name: corex-example
spec:
  containers:
  - name: corex-example
    image: registry.iluvatar.com.cn:10443/k8s/corex:5.0.0
    command: ["/usr/local/corex/bin/ixsmi"]
    args: ["-l"]
    resources:
      limits:
        iluvatar.com/gpu: 1 # requesting 1 GPUs
EOF

kubectl logs corex-example
```

The relevant resource request is:

```yaml
resources:
  limits:
    iluvatar.com/gpu: 1
```

GPU resources must be specified in `limits`. Kubernetes uses the same value as
the resource request for extended resources.

## Configuring the Device Plugin



### Configuration File

The default static and Helm deployments create an `ix-config` ConfigMap with
the following data:

```yaml
resourceName: "iluvatar.com/gpu"
flags:
  splitboard: true
  usevolcano: false
  reset_gpu: false
  log_to_file: false
sharing:
  timeSlicing:
    replicas: 0
```

The `sharing` section, `log_to_file` option, and CDI / device-list fields under
`flags.plugin` may be omitted when their default behavior is desired.

### Configuration Options


| Field                                   | Type           | Default                                              | Description                                                                                                     |
| --------------------------------------- | -------------- | ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `resourceName`                          | string         | `iluvatar.com/gpu`                                   | Kubernetes extended resource name advertised by the plugin.                                                     |
| `flags.splitboard`                      | boolean        | `true` in deployment manifests                       | Expose chips on a supported multi-chip board as separate devices.                                               |
| `flags.usevolcano`                      | boolean        | `false`                                              | Enable coordination with the IX Volcano integration.                                                            |
| `flags.reset_gpu`                       | boolean        | `false`                                              | Enable GPU reset handling (**Experimental**).                                                                   |
| `flags.log_to_file`                     | boolean        | `false`                                              | Write logs to `/var/log/iluvatarcorex/ix-device-plugin/ix-device-plugin.log`; logs remain on stderr by default. |
| `flags.ixDriverRoot`                    | string         | `/usr/local/corex`                                   | Host driver root used when rewriting CDI `hostPath` values.                                                       |
| `flags.ixDevRoot`                       | string         | `/`                                                  | Host dev root used when rewriting CDI device nodes.                                                              |
| `flags.plugin.passDeviceSpecs`          | boolean        | `false`                                              | Pass `DeviceSpec` entries on Allocate so `/dev/iluvatar*` is in the devices cgroup.                             |
| `flags.plugin.deviceListStrategy`       | string or list | `envvar`                                             | How to pass allocated devices: `envvar`, `volume-mounts`, `cdi-annotations`, `cdi-cri`; multiple may be combined. |
| `flags.plugin.deviceIDStrategy`         | string         | `uuid`                                               | Device identifier for CDI and device list injection: `uuid` or `index`.                                         |
| `flags.plugin.cdiAnnotationPrefix`      | string         | `cdi.k8s.io/`                                        | Prefix for CDI annotations.                                                                                     |
| `flags.plugin.ixCDIHookPath`            | string         | `/usr/local/iluvatar/toolkit/ix-cdi-hook`            | Path to `ix-cdi-hook` on the host.                                                                               |
| `flags.plugin.containerDriverRoot`      | string         | `/driver-root`                                       | Driver root as seen inside the device-plugin container.                                                          |
| `sharing.timeSlicing.replicas`          | integer        | `0`                                                  | Number of logical replicas per physical device; `0` disables sharing.                                           |


Notes:

- By default the plugin sets `IX_VISIBLE_DEVICES` and `IX_REPLICA_DEVICES` only; it does not pass device node `DeviceSpec` entries unless `flags.plugin.passDeviceSpecs` is enabled.
- When a CDI strategy is enabled, the plugin writes a CDI spec under `/var/run/cdi` at startup.

### Command-Line Flags and Environment Variables

The device plugin reads its config from `/ixconfig/ix-config`. You can override
individual fields by setting CLI flags or environment variables.

Only explicitly supplied flags or environment variables override values from the
config file.


| Flag                       | Environment variable     | Description                                                                                    |
| -------------------------- | ------------------------ | ---------------------------------------------------------------------------------------------- |
| `--splitboard`             | `SPLIT_BOARD`            | Override multi-chip board splitting.                                                           |
| `--usevolcano`             | `USE_VOLCANO`            | Override Volcano integration.                                                                  |
| `--reset_gpu`              | `RESET_GPU`              | Override GPU reset support (**Experimental**).                                                 |
| `--log_to_file`            | `LOG_TO_FILE`            | Write logs to `/var/log/iluvatarcorex/ix-device-plugin/ix-device-plugin.log`.                  |
| `--pass-device-specs`      | `PASS_DEVICE_SPECS`      | Pass `DeviceSpec` entries on Allocate (CPUManager or no-toolkit fallback).                     |
| `--device-list-strategy`   | `DEVICE_LIST_STRATEGY`   | Device list injection strategy; repeat the flag or pass a comma-separated list of strategies. |
| `--device-id-strategy`     | `DEVICE_ID_STRATEGY`     | Device identifier passed to the runtime: `uuid` or `index`.                                  |
| `--cdi-annotation-prefix` | `CDI_ANNOTATION_PREFIX`  | Prefix for CDI annotations.                                                                    |
| `--ix-cdi-hook-path`       | `IX_CDI_HOOK_PATH`       | Path to `ix-cdi-hook` on the host.                                                             |
| `--container-driver-root`  | `CONTAINER_DRIVER_ROOT`  | Driver root as seen inside the device-plugin container.                                        |
| `--ix-driver-root`         | `IX_DRIVER_ROOT`         | Host driver root used when rewriting CDI `hostPath` values.                                  |
| `--ix-dev-root`            | `IX_DEV_ROOT`            | Host dev root used when rewriting CDI device nodes.                                           |




### Splitting a Multi-Chip Board

Set `splitboard: true` to expose each chip on a supported multi-chip board as a
separate allocatable device:

```yaml
flags:
  splitboard: true
```

For example, one BI-V150 board with two GPU chips is advertised as:

```text
Capacity:
  iluvatar.com/gpu: 2
```

Set `splitboard: false` to advertise one resource per board.

### Sharing GPUs with Time-Slicing

Time-slicing creates multiple logical resource replicas for each physical
device:

```yaml
flags:
  splitboard: false
  reset_gpu: false
sharing:
  timeSlicing:
    replicas: 4
```

With two physical GPUs, this configuration advertises eight
`iluvatar.com/gpu` resources.

### CDI and Device List Injection

Configure how allocated GPUs are passed to the container runtime. The default
strategy is `envvar`, which sets `IX_VISIBLE_DEVICES` only.

Use CDI strategies when the IX container runtime should inject devices via CDI
specs. The plugin writes a CDI spec to `/var/run/cdi` at startup when
`cdi-annotations` or `cdi-cri` is enabled.

Example config file:

```yaml
flags:
  ixDriverRoot: /usr/local/corex
  plugin:
    deviceListStrategy: cdi-cri
    deviceIDStrategy: uuid
    ixCDIHookPath: /usr/local/iluvatar/toolkit/ix-cdi-hook
```

Enable legacy device node injection (for CPUManager or environments without the
IX container toolkit):

```yaml
flags:
  plugin:
    passDeviceSpecs: true
```

Multiple strategies can be combined:

```yaml
flags:
  plugin:
    deviceListStrategy:
      - envvar
      - cdi-cri
```

Helm equivalent:

```shell
helm upgrade --install ix-device-plugin \
  deployment/helm/ix-device-plugin \
  --namespace kube-system \
  --set deviceListStrategy=cdi-cri \
  --set deviceIDStrategy=uuid \
  --set compatWithCPUManager=true
```

## Deployment with Helm



### Installing the Chart

Install or upgrade the local chart:

```shell
helm dependency update deployment/helm/ix-device-plugin

helm upgrade --install ix-device-plugin \
  deployment/helm/ix-device-plugin \
  --namespace kube-system \
  --create-namespace \
  --set image.repository=registry.iluvatar.com.cn/k8s/ix-device-plugin \
  --set image.tag=5.1.0
```



### Common Chart Values


| Value                                   | Default            | Description                                                                                    |
| --------------------------------------- | ------------------ | ---------------------------------------------------------------------------------------------- |
| `image.repository`                      | `ix-device-plugin` | Device plugin image repository.                                                                |
| `image.tag`                             | `5.1.0`            | Device plugin image tag.                                                                       |
| `image.pullPolicy`                      | `IfNotPresent`     | Image pull policy.                                                                             |
| `resourceName.resourceName`             | `iluvatar.com/gpu` | Advertised extended resource name.                                                             |
| `devicePlugin.enabled`                  | `true`             | Deploy the device plugin DaemonSet.                                                            |
| `ixConfig.flags.splitboard`             | `true`             | Enable multi-chip board splitting.                                                             |
| `ixConfig.flags.usevolcano`             | `false`            | Enable Volcano integration.                                                                    |
| `ixConfig.flags.reset_gpu`              | `false`            | Enable GPU reset handling (**Experimental**).                                                  |
| `ixConfig.flags.log_to_file`            | unset (`false`)    | Enable file logging.                                                                           |
| `ixConfig.sharing.timeSlicing.replicas` | unset (`0`)        | Configure logical replicas per device.                                                         |
| `deviceListStrategy`                    | unset (`envvar`)   | Device list strategy; empty omits the env var and uses the binary default.                     |
| `deviceIDStrategy`                      | unset (`uuid`)     | Device ID strategy for CDI and device list injection.                                          |
| `compatWithCPUManager`                  | `true`             | Sets `PASS_DEVICE_SPECS` so Allocate mounts `/dev/iluvatar*` via `DeviceSpec`. Set `false` when toolkit alone should inject devices. |
| `cdi.annotationPrefix`                  | unset              | Override CDI annotation prefix; empty uses the binary default (`cdi.k8s.io/`).                 |
| `cdi.hookPath`                          | unset              | Path to `ix-cdi-hook` on the host; empty uses the binary default.                              |
| `ixDriverRoot`                          | unset              | Host driver root for CDI; empty uses the binary default (`/usr/local/corex`).                  |
| `ixfd.enabled`                          | `false`            | Deploy IX Feature Discovery.                                                                   |
| `nfd.enabled`                           | `false`            | Deploy the Node Feature Discovery subchart.                                                    |


See `deployment/helm/ix-device-plugin/values.yaml` for all image, security,
resource, scheduling, volume, and probe settings.

### Deploying IX Feature Discovery

Deploy the plugin, IX Feature Discovery, and Node Feature Discovery together:

```shell
helm upgrade --install ix-device-plugin \
  deployment/helm/ix-device-plugin \
  --namespace kube-system \
  --create-namespace \
  --set ixfd.enabled=true \
  --set nfd.enabled=true
```

Deploy IX Feature Discovery without the device plugin:

```shell
helm upgrade --install ix-feature-discovery \
  deployment/helm/ix-device-plugin \
  --namespace kube-system \
  --create-namespace \
  --set devicePlugin.enabled=false \
  --set ixfd.enabled=true \
  --set nfd.enabled=true
```

When IX Feature Discovery is enabled, the chart also installs the
`NodeTopology` custom resource definition. If Node Feature Discovery already
exists in the cluster, leave `nfd.enabled=false`.

For a static-manifest deployment, install NFD first, then apply the
ix-feature-discovery manifest:

```shell
kubectl apply -k https://github.com/kubernetes-sigs/node-feature-discovery/deployment/overlays/default?ref=v0.17.3
kubectl apply -f deployment/static/ix-feature-discovery.yaml
```

## Building



### Building Binaries and an Image

Build all command binaries:

```shell
make plugin
```

Build the local image, including the required binaries and image assets:

```shell
make all
```

Override the image registry, version, or architecture as needed:

```shell
REGISTRY=registry.iluvatar.com.cn/k8s VERSION=5.1.0 ARCH=x86_64 make image
```

Supported architecture values are `x86_64`, `arm64`, and `aarch64`.

### Publishing a Multi-Architecture Image

Build and push the x86 image, then create the unified tag:

```shell
REGISTRY=registry.iluvatar.com.cn/k8s VERSION=5.1.0 ARCH=x86_64 make image-push
REGISTRY=registry.iluvatar.com.cn/k8s VERSION=5.1.0 ARCH=x86_64 make image-multi
```

Build the ARM image on an ARM builder and append it to the unified tag:

```shell
REGISTRY=registry.iluvatar.com.cn/k8s VERSION=5.1.0 ARCH=arm64 make image-push
REGISTRY=registry.iluvatar.com.cn/k8s VERSION=5.1.0 make image-patch-arm
```

The resulting unified image is
`registry.iluvatar.com.cn/k8s/ix-device-plugin:5.1.0`.

### Publishing the Helm Chart

Package and push the chart to the configured OCI registry:

```shell
REGISTRY=registry.iluvatar.com.cn/k8s make chart-push
```



## Testing



### Unit Tests

Run unit tests without a Kubernetes cluster:

```shell
go test ./... -v
```



### End-to-End Tests

Run tests against an existing Kubernetes cluster:

```shell
E2E_RUN=true \
E2E_IMAGE_REPOSITORY=registry.iluvatar.com.cn/k8s/ix-device-plugin \
E2E_IMAGE_TAG=5.1.0 \
make test-e2e
```

Without `E2E_RUN=true`, the Go E2E tests are skipped.

Run the local kind workflow:

```shell
make test-e2e-dev
```

The local workflow builds the plugin image by default, creates or reuses the
kind cluster under `demo/clusters/kind`, loads the image, installs the Helm
chart, and runs the E2E suite. It requires `go`, `helm`, `kind`, and `docker`.

Useful environment variables include:


| Variable              | Default                            | Description                                      |
| --------------------- | ---------------------------------- | ------------------------------------------------ |
| `KUBECONFIG`          | `$HOME/.kube/config`               | Kubernetes client configuration.                 |
| `HELM_CHART`          | `deployment/helm/ix-device-plugin` | Chart path used by the tests.                    |
| `E2E_TIMEOUT_SECONDS` | `1800` in the local runner         | Test operation timeout.                          |
| `E2E_RESOURCE_NAME`   | `iluvatar.com/gpu`                 | Expected GPU resource name.                      |
| `E2E_GPU_JOB_FILE`    | `testdata/job-1.yaml`              | GPU job manifest used by the device plugin test. |
| `DEV_BUILD_IMAGE`     | `true`                             | Build the image before the local kind test.      |
| `DEV_LOAD_IMAGE`      | `true`                             | Load the image into kind before testing.         |




## Changelog

See [CHANGELOG.md](CHANGELOG.md).