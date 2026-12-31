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
package fdlabel

import (
	"fmt"
	"strconv"
	"strings"

	"k8s.io/klog/v2"

	"gitee.com/deep-spark/ix-device-plugin/pkg/fdconfig"
	"gitee.com/deep-spark/ix-device-plugin/pkg/fdresource"
)

// NewIXDeviceLabeler creates a new labeler for the specified resource manager.
func NewIXDeviceLabeler(manager fdresource.Manager, config *fdconfig.Config) (Labeler, error) {
	if err := manager.Init(); err != nil {
		return nil, fmt.Errorf("failed to initialize resource manager: %v", err)
	}
	defer func() {
		if err := manager.Shutdown(); err != nil {
			klog.Errorf("failed to shutdown resource manager: %v", err)
		}
	}()

	devices, err := manager.GetDevices()
	if err != nil {
		return nil, fmt.Errorf("error retrieving devices: %v", err)
	}

	if len(devices) == 0 {
		klog.Info("No devices detected, returning empty labeler")
		return empty{}, nil
	}

	machineTypeLabeler, err := newMachineTypeLabeler(*config.Flags.MachineTypeFile)
	if err != nil {
		return nil, fmt.Errorf("failed to construct machine type labeler: %v", err)
	}

	versionLabeler, err := ixmlVersionLabeler(manager)
	if err != nil {
		return nil, fmt.Errorf("failed to construct version labeler: %v", err)
	}

	ixResourceLabeler, err := newIXResourceLabeler(manager)
	if err != nil {
		return nil, fmt.Errorf("error creating resource labeler: %v", err)
	}

	l := Merge(
		machineTypeLabeler,
		versionLabeler,
		ixResourceLabeler,
	)

	return l, nil
}

// ixmlVersionLabeler creates a labeler that generates the driver and runtime version labels.
func ixmlVersionLabeler(manager fdresource.Manager) (Labeler, error) {
	driverVersion, err := manager.GetIXDriverVersion()
	if err != nil {
		return nil, fmt.Errorf("error retrieving ix driver version: %v", err)
	}

	driverVersionSplit := strings.Split(driverVersion, ".")
	if len(driverVersionSplit) > 3 || len(driverVersionSplit) < 2 {
		return nil, fmt.Errorf("invalid driver version format: Version \"%s\" does not match format \"X.Y[.Z]\"", driverVersion)
	}

	driverMajor := driverVersionSplit[0]
	driverMinor := driverVersionSplit[1]
	driverRev := ""
	if len(driverVersionSplit) > 2 {
		driverRev = driverVersionSplit[2]
	}

	cudaMajor, cudaMinor, err := manager.GetCudaRuntimeVersion()
	if err != nil {
		return nil, fmt.Errorf("error retrieving CUDA runtime version: %v", err)
	}

	labels := Labels{
		nodeLabelPrefix + "/ix.driver-version.full":     driverVersion,
		nodeLabelPrefix + "/ix.driver-version.major":    driverMajor,
		nodeLabelPrefix + "/ix.driver-version.minor":    driverMinor,
		nodeLabelPrefix + "/ix.driver-version.revision": driverRev,
		nodeLabelPrefix + "/cuda.runtime-version.full":  fmt.Sprintf("%d.%d", *cudaMajor, *cudaMinor),
		nodeLabelPrefix + "/cuda.runtime-version.major": fmt.Sprintf("%d", *cudaMajor),
		nodeLabelPrefix + "/cuda.runtime-version.minor": fmt.Sprintf("%d", *cudaMinor),
	}
	return labels, nil
}

// newIXResourceLabeler creates a labeler for available IX resources.
func newIXResourceLabeler(manager fdresource.Manager) (Labeler, error) {
	devices, err := manager.GetDevices()
	if err != nil {
		return nil, fmt.Errorf("error retrieving devices: %v", err)
	}

	counts := make(map[string]int)
	memorys := make(map[string]string)
	for i, dev := range devices {
		name, err := dev.GetName()
		if err != nil {
			klog.Warningf("skip device index %d: failed to get name: %v", i, err)
			continue
		}
		memory, err := dev.GetTotalMemoryMB()
		if err != nil {
			klog.Warningf("skip device %s (index %d): failed to get memory: %v", name, i, err)
			continue
		}
		klog.Infof("Successfully retrieved memory for device %s: %d (MB)", name, memory)

		counts[name]++
		memorys[name] = strconv.Itoa(int(memory))
	}

	var labelers labelerList
	if len(counts) == 0 {
		klog.Info("No GPUs detected, setting gpu.present to false")
		labelers = append(labelers, Labels{nodeLabelPrefix + "/gpu.present": "false"})
	} else {
		klog.Info("GPUs detected, setting gpu.present to true")
		labelers = append(labelers, Labels{nodeLabelPrefix + "/gpu.present": "true"})
	}

	if len(counts) > 1 {
		var names []string
		for n := range counts {
			names = append(names, n)
		}
		klog.Warningf("Multiple device types detected: %v", names)
	}

	for name, count := range counts {
		l := Labels{
			nodeLabelPrefix + "/gpu.product": name,
			nodeLabelPrefix + "/gpu.count":   strconv.Itoa(count),
			nodeLabelPrefix + "/gpu.memory":  memorys[name],
		}
		labelers = append(labelers, l)
	}

	labels, err := labelers.Labels()
	if err != nil {
		return nil, err
	}

	return Merge(labels), nil
}
