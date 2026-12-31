/*
 * Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
 * All Rights Reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License"); you may
 * not use this file except in compliance with the License. You may obtain
 * a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package fdresource

import (
	"strings"

	ixml "gitee.com/deep-spark/ix-device-plugin/pkg/ixml"
	"k8s.io/klog/v2"
)

type ixmlLib struct {
}

var _ Manager = (*ixmlLib)(nil)

// NewIXMLManager creates a new manager that uses IXML to query and manage devices
func NewIXMLManager() Manager {
	m := ixmlLib{}
	return m
}

// GetCudaRuntimeVersion : Return the cuda runtime version using IXML
func (l ixmlLib) GetCudaRuntimeVersion() (*uint, *uint, error) {
	major, minor, err := ixml.GetCudaRuntimeVersion()
	if err != nil {
		return nil, nil, err
	}
	klog.Infof("success to get cuda runtime version, major: %d, minor: %d", major, minor)
	return &major, &minor, nil
}

// GetDevices returns the IXML devices for the manager
func (l ixmlLib) GetDevices() ([]Device, error) {
	count, err := ixml.GetDeviceCount()
	if err != nil {
		return nil, err
	}

	var devices []Device
	for idx := uint(0); idx < count; idx++ {
		devRef, err := ixml.NewDeviceByIndex(idx)
		if err != nil {
			klog.Warningf("skip device index %d: failed to get handle: %v", idx, err)
			continue
		}

		device := ixmlDevice{
			Device: devRef,
		}
		devices = append(devices, device)
	}

	return devices, nil
}

// GetIXDriverVersion returns the ix driver version
func (l ixmlLib) GetIXDriverVersion() (string, error) {
	v, err := ixml.GetDriverVersion()
	if err != nil {
		return "", err
	}
	klog.Infof("success to get ix driver version: %s", v)
	return v, nil
}

// Init initialises the library
func (l ixmlLib) Init() error {
	return ixml.Init()
}

// Shutdown shuts down the library
func (l ixmlLib) Shutdown() error {
	return ixml.Shutdown()
}

type ixmlDevice struct {
	ixml.Device
}

var _ Device = (*ixmlDevice)(nil)

// GetName returns the device name.
func (d ixmlDevice) GetName() (string, error) {
	name, err := d.Device.DeviceGetName() // name example: "Iluvatar BI-V150S", "MR-V100X"
	if err != nil {
		return "", err
	}
	klog.Infof("success to get device name: %s", name)

	prefixes := []string{"Iluvatar", "iluvatar"}
	for _, prefix := range prefixes {
		if len(name) >= len(prefix) && name[:len(prefix)] == prefix {
			name = name[len(prefix):]
			break
		}
	}

	return strings.TrimSpace(name), nil
}

// GetTotalMemoryMB returns the total memory on a device in MB
func (d ixmlDevice) GetTotalMemoryMB() (uint64, error) {
	mem, err := d.Device.DeviceGetMemoryInfo()
	if err != nil {
		return 0, err
	}
	klog.Infof("success to get device memory: %d (MB)", mem.Total)

	return mem.Total, nil
}
