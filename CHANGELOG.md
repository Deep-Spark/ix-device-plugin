# IluvatarCorex Device Plugin Changelog

## v5.1.0

- Add CDI (Container Device Interface) support for passing allocated GPUs to the container runtime.
- Add configurable device list strategies: `envvar`, `volume-mounts`, `cdi-annotations`, and `cdi-cri` (default: `envvar` via `IX_VISIBLE_DEVICES` only).
- Add device ID strategy option (`uuid` or `index`) for CDI and device list injection.
- Add `pass-device-specs` flag to optionally pass `DeviceSpec` entries on Allocate (for CPUManager or no-toolkit fallback); standalone Helm `compatWithCPUManager` and static manifest default `PASS_DEVICE_SPECS=true`.
- Generate CDI spec files under `/var/run/cdi` at plugin startup when a CDI strategy is enabled.
- Add config file fields under `flags.plugin` and CLI flags / environment variables for CDI and device-list settings.
- Add Helm chart values (`deviceListStrategy`, `deviceIDStrategy`, `compatWithCPUManager`, `cdi.*`, `ixDriverRoot`) and mount `/var/run/cdi` in static and Helm deployments.

## v5.0.0
- Integrate ix-feature-discovery / NFD.
- Default logs to stdout/stderr, with optional file logging configuration.
- Container image no longer depends on `libixml.so` and `ixsmi`; use host CoreX mounts instead.
- Collect node topology via the NodeTopology custom resource.
- Add a greedy algorithm for device selection.
- Refactor GPU reset handling.
- Support multi-architecture image builds.

## v4.4.0
- Mount `/dev/itrctl` for driver 4.4.0 compatibility
- Add support for GPU resetting.
- Add real-time detection support for GPU remove/rescan.
- Fix visible device environment variable issues. 
- Fix possible vulnerabilities by updating dependencies.
