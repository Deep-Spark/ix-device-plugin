/*
Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
All Rights Reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package config

const DeviceName = "iluvatar"
const HostPathPrefix = "/dev/"
const ContainerPathPrefix = "/dev/"
const UdevWatcherSubsystem = "iluvatar-sys"
const ConfigDirectory = "/ixconfig/ix-config"

const (
	DeviceListStrategyEnvVar         = "envvar"
	DeviceListStrategyVolumeMounts   = "volume-mounts"
	DeviceListStrategyCDIAnnotations = "cdi-annotations"
	DeviceListStrategyCDICRI         = "cdi-cri"

	DeviceIDStrategyUUID  = "uuid"
	DeviceIDStrategyIndex = "index"

	DefaultCDIAnnotationPrefix = "cdi.k8s.io/"
	DefaultIxCDIHookPath       = "/usr/local/iluvatar/toolkit/ix-cdi-hook"
	DefaultContainerDriverRoot = "/driver-root"
	DefaultIxDriverRoot        = "/usr/local/corex"
	DefaultIxDevRoot           = "/"
	DefaultCDIVendor           = "k8s.device-plugin.iluvatar.com"
	DefaultCDIClass            = "gpu"

	DeviceListEnvVar                          = "IX_VISIBLE_DEVICES"
	ReplicaDevicesEnvVar                      = "IX_REPLICA_DEVICES"
	DeviceListAsVolumeMountsHostPath          = "/dev/null"
	DeviceListAsVolumeMountsContainerPathRoot = "/var/run/iluvatar-container-devices"
)
