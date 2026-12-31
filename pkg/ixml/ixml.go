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

package ixml

import (
	"sync/atomic"

	goixml "gitee.com/deep-spark/go-ixml/pkg/ixml"
)

var ixmlInitialized atomic.Bool

// MemoryInfo contains information of a gpu device.
type MemoryInfo struct {
	Total uint64
	Used  uint64
	Free  uint64
}

// PciInfo contains of information of a gpu device.
type PciInfo struct {
	Bus            uint
	BusId          string
	BusIdLegacy    string
	Device         uint
	Domain         uint
	PciDeviceId    uint
	PciSubSystemId uint
}

// PowerLimitConstraints contains of the limitation of a gpu device.
type PowerLimitConstraints struct {
	MaxLimit uint
	MinLimit uint
}

// ClockInfo contains of all clock information of a gpu device.
type ClockInfo struct {
	Mem uint
	Sm  uint
}

// Utilization contains of the percent of gpu and memory used.
type Utilization struct {
	GPU uint
	Mem uint
}

type Health uint64

// Device defines the implementation of specified device.
type Device interface {
	// DeviceGetName returns the name of the gpu.
	DeviceGetName() (string, error)

	// DeviceGetMinorNumber returns the minor number.
	DeviceGetMinorNumber() (uint, error)

	// DeviceGetUUID returns the uuid of the gpu.
	DeviceGetUUID() (string, error)

	// DeviceGetSerial returns the serial number of the gpu.
	DeviceGetSerial() (string, error)

	// DeviceGetIndex returns the index of the gpu.
	DeviceGetIndex() (uint, error)

	// DeviceGetFanSpeed returns the value of the gpu fan speed.
	DeviceGetFanSpeed() (uint, error)

	// DeviceGetMemoryInfo returns the memory status of the gpu.
	DeviceGetMemoryInfo() (MemoryInfo, error)

	// DeviceGetTemperature returns the current temperature of the gpu.
	DeviceGetTemperature() (uint, error)

	// DeviceGetPciInfo returns the pci information of the gpu.
	DeviceGetPciInfo() (PciInfo, error)

	// DeviceGetPowerUsage returns the current power usage of the gpu.
	DeviceGetPowerUsage() (uint, error)

	// DeviceGetPowerLimitConstraints returns the power limitation of the gpu.
	DeviceGetPowerLimitConstraints() (PowerLimitConstraints, error)

	// DeviceGetClockInfo returns the sm clock and memory clock of the gpu.
	DeviceGetClockInfo() (ClockInfo, error)

	// DeviceGetUtilization returns gpu and memory used percent.
	DeviceGetUtilization() (Utilization, error)

	//DeviceGetHealth return the health status of the GPU
	DeviceGetHealth() (Health, error)

	// DeviceGetEccErros returns single-bit and double-bit ECC totals.
	DeviceGetEccErros() (uint32, uint32, error)

	// ixmlDeviceGetGpuBusyStatus was removed from go-ixml.
	// DeviceGetGpuBusyStatus returns GPU busy status.
	// DeviceGetGpuBusyStatus() (uint32, error)

	// ixmlDeviceFastClearDevice was removed from go-ixml.
	// DeviceFastClearDevice clears device context quickly.
	// DeviceFastClearDevice(uuid string) error

	// DeviceGetComputeAllProcesses returns the all process info of the device.
	DeviceGetComputeAllProcesses() ([]goixml.Info, error)

	// DeviceReset resets the device.
	DeviceReset(uuid string) error

	// DeviceSetResetStatus sets reset status for the device.
	DeviceSetResetStatus(status uint32) error

	//DeviceGetNumaNode return the numa node of the specific GPU
	DeviceGetNumaNode() (bool, int, error)

	// DeviceGetTopology returns the topology level between two devices.
	DeviceGetTopology(device2 *Device) (goixml.GpuTopologyLevel, error)

	// DeviceGetP2PStatus returns the p2p status between two devices.
	DeviceGetP2PStatus(device2 *Device, p2pIndex goixml.GpuP2PCapsIndex) (goixml.GpuP2PStatus, error)

	// DeviceGetNvLinkLinkCount returns active NVLink number between two devices.
	DeviceGetNvLinkLinkCount(device2 *Device) (uint32, error)

	// DeviceGetBoardPosition returns the board position of the device.
	DeviceGetBoardPosition() (bool, int)
}

// Init
func Init() error {
	if ixmlInitialized.Load() {
		return nil
	}
	if err := deviceInit(); err != nil {
		ixmlInitialized.Store(false)
		return err
	}

	ixmlInitialized.Store(true)
	return nil
}

// Shutdown
func Shutdown() error {
	// Mark unavailable first so callers can silence transient errors
	// during the reset window between Shutdown and Init.
	ixmlInitialized.Store(false)
	if err := deviceShutdown(); err != nil {
		return err
	}

	return nil
}

func IsInitialized() bool {
	return ixmlInitialized.Load()
}

// GetDeviceCount get the number of gpu.
func GetDeviceCount() (uint, error) {
	return getDeviceCount()
}

// GetDriverVersion get the current driver version.
func GetDriverVersion() (string, error) {
	return getDriverVersion()
}

// GetCudaVersion get which CUDA version is used.
func GetCudaVersion() (string, error) {
	return getCudaVersion()
}

// GetCudaRuntimeVersion gets CUDA runtime major/minor version.
func GetCudaRuntimeVersion() (uint, uint, error) {
	return getCudaRuntimeVersion()
}

func GetIxmlVersion() (string, error) {
	return getIxmlVersion()
}

// NewDeviceByIndex creates a device instance by index.
func NewDeviceByIndex(index uint) (Device, error) {
	dev, err := getDeviceByIndex(index)
	if err != nil {
		return nil, err
	}

	return dev, nil
}

// NewDeviceByUUID create a device instance by uuid.
func NewDeviceByUUID(uuid string) (Device, error) {
	dev, err := getDeviceByUUID(uuid)
	if err != nil {
		return nil, err
	}

	return dev, nil
}

// TODO use /proc/pid/status to check if pid is ix-device-plugin or ixexporter
func CanReset(processInfos []goixml.Info) bool {
	for _, processInfo := range processInfos {
		if processInfo.UsedGpuMemory > 0 {
			return false
		}
	}
	processNumRemain := 0
	for _, processInfo := range processInfos {
		if processInfo.Pid > 0 {
			processNumRemain++
		}
	}
	if processNumRemain <= 1 {
		return true
	}
	return false
}
