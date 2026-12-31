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

package dpm

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gitee.com/deep-spark/ix-device-plugin/pkg/cdi"
	"gitee.com/deep-spark/ix-device-plugin/pkg/config"
	"gitee.com/deep-spark/ix-device-plugin/pkg/gpuallocator"
	"gitee.com/deep-spark/ix-device-plugin/pkg/kube"
	"github.com/google/uuid"
	"golang.org/x/net/context"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	pluginapi "k8s.io/kubelet/pkg/apis/deviceplugin/v1beta1"
	cdiapi "tags.cncf.io/container-device-interface/pkg/cdi"
)

// resourceName is the name to identify iluvatar device plugin
var ResourceName string = "iluvatar.com/gpu"

// iluvatarDevicePlugin is the implementation of iluvatar device plugin
type iluvatarDevicePlugin struct {
	iluvatarDevice

	name string

	stopList chan struct{}

	resetAllocateMu sync.Mutex

	deviceListStrategies config.DeviceListStrategies
	deviceIDStrategy     string
	cdiHandler           cdi.Interface
	cdiAnnotationPrefix  string
	passDeviceSpecs      bool
}

// GetDevicePluginOptions returns the values of the optional settings for this plugin
func (p *iluvatarDevicePlugin) GetDevicePluginOptions(context.Context, *pluginapi.Empty) (*pluginapi.DevicePluginOptions, error) {
	return &pluginapi.DevicePluginOptions{GetPreferredAllocationAvailable: true}, nil
}

// PreStartContainer allows kubelet to pass reinitialized devices to containers.
func (p *iluvatarDevicePlugin) PreStartContainer(context.Context, *pluginapi.PreStartContainerRequest) (*pluginapi.PreStartContainerResponse, error) {
	klog.Info("PreStartContainer...")
	return &pluginapi.PreStartContainerResponse{}, nil
}

// ListAndWatch lists devices
func (p *iluvatarDevicePlugin) ListAndWatch(e *pluginapi.Empty, s pluginapi.DevicePlugin_ListAndWatchServer) error {
	devs := p.devSet.CachedDevices()

	klog.Info("Start to list and watch GPU.")

	for _, dev := range devs {
		klog.Infof("L->    %v\n", dev)
	}

	s.Send(&pluginapi.ListAndWatchResponse{Devices: devs})

	for {
		select {
		case <-p.stopList:
			klog.Info("Stoping list and watch GPU.")

			return nil
		case dev := <-p.deviceCh:
			devs := p.devSet.CachedDevices()
			if dev.Replicas == -1 {
				for _, dev := range devs {
					klog.Infof("L->    %v\n", dev)
				}
			} else {
				if dev.Exposed[0].Health == pluginapi.Unhealthy {
					klog.Infof("'%s' device marked unhealthy: %s", p.name, dev.UUID)
				} else {
					klog.Infof("'%s' device marked healthy: %s", p.name, dev.UUID)
				}
			}
			s.Send(&pluginapi.ListAndWatchResponse{Devices: devs})
		}
	}
}

// GetPreferredAllocation returns the preferred allocation from the set of devices specified in the request
func (p *iluvatarDevicePlugin) GetPreferredAllocation(ctx context.Context, r *pluginapi.PreferredAllocationRequest) (*pluginapi.PreferredAllocationResponse, error) {
	klog.Info("Start to GetPreferred Allocation.")
	response := &pluginapi.PreferredAllocationResponse{}
	claimed := map[types.UID]struct{}{}

	for _, req := range r.ContainerRequests {
		if ids, ok := p.claimVolcanoPreferred(req.AvailableDeviceIDs, req.MustIncludeDeviceIDs, int(req.AllocationSize), claimed); ok {
			response.ContainerResponses = append(response.ContainerResponses, &pluginapi.ContainerPreferredAllocationResponse{DeviceIDs: ids})
			continue
		}
		IDs, err := p.alignedAlloc(req.AvailableDeviceIDs, req.MustIncludeDeviceIDs, int(req.AllocationSize))
		if err != nil {
			klog.Infof("can't use prefered functionality:%v\n", err)
			return nil, err
		}
		resp := &pluginapi.ContainerPreferredAllocationResponse{DeviceIDs: IDs}
		response.ContainerResponses = append(response.ContainerResponses, resp)
	}
	return response, nil
}

// claimVolcanoPreferred returns the scheduler's DevVolcano IDs when they can be
// locked by kubelet. Replica mode stays on ReplicaPolicy. When no right-size
// annotation is visible yet, it waits the same number of attempts as GetMatchedPod.
func (p *iluvatarDevicePlugin) claimVolcanoPreferred(available, mustInclude []string, size int, claimed map[types.UID]struct{}) ([]string, bool) {
	if p.kubeclient == nil || p.devSet == nil || p.devSet.Replicas > 0 {
		return nil, false
	}

	for attempt := 0; attempt < kube.GetPodFromInformerTime; attempt++ {
		pods := p.kubeclient.GetActivePodListCache()
		ids, pod, ok := kube.VolcanoPreferredIDs(pods, available, mustInclude, size, claimed)
		if ok {
			claimed[pod.UID] = struct{}{}
			kube.MarkPredicateConsumed(pod)
			if p.kubeclient.Client != nil {
				_ = p.kubeclient.TryUpdatePodCacheAnnotation(pod, map[string]string{
					kube.PodPredicateTime: strconv.FormatUint(math.MaxUint64, 10),
				})
			}
			klog.Infof("preferred allocation uses DevVolcano pod %s/%s ids %v", pod.Namespace, pod.Name, ids)
			return ids, true
		}
		if !kube.VolcanoAnnotationPending(pods, size, claimed) {
			return nil, false
		}
		if attempt == kube.GetPodFromInformerTime-1 {
			break
		}
		klog.Infof("DevVolcano annotation for size %d not visible yet, retry %d", size, attempt)
		time.Sleep(time.Second)
	}
	return nil, false
}

// GetPreferredAllocation returns the preferred allocation from the set of devices specified in the request
func (p *iluvatarDevicePlugin) alignedAlloc(available, required []string, size int) ([]string, error) {
	var devices []string
	if p.devSet.Replicas > 0 {
		arg := gpuallocator.ReplicaPolicyArgs{Device: p.devSet.BuildReplicaMap(), Available: available, Required: required, Size: size}
		devices = gpuallocator.NewReplicaPolicy().Allocate(gpuallocator.PolicyArgs(arg))

	} else {
		availableDevices, err := p.devSet.Filter(available)
		if err != nil {
			return nil, fmt.Errorf("unable to retrieve list of available devices: %v", err)
		}

		requiredDevices, err := p.devSet.Filter(required)
		if err != nil {
			return nil, fmt.Errorf("unable to retrieve list of required devices: %v", err)
		}

		arg := gpuallocator.BestPolicyArgs{Available: availableDevices, Required: requiredDevices, Size: size}

		devices = gpuallocator.NewBestEffortPolicy().Allocate(gpuallocator.PolicyArgs(arg))

	}
	return devices, nil
}

// Allocate returns list of devices.
func (p *iluvatarDevicePlugin) Allocate(ctx context.Context, reqs *pluginapi.AllocateRequest) (*pluginapi.AllocateResponse, error) {
	responses := &pluginapi.AllocateResponse{}
	klog.Infof("Allocate request: %v", reqs)

	containerReqDeviceIDs := make([][]string, 0, len(reqs.ContainerRequests))
	uuidResetMap := make(map[string]struct{})

	for _, req := range reqs.ContainerRequests {
		// Kubelet already locked the IDs returned by GetPreferredAllocation.
		// Substituting DevVolcano here leaves kubelet holding a different set.
		ids := req.DevicesIDs
		devices, err := p.resolveDevices(ids)
		if err != nil {
			return nil, err
		}
		for _, dev := range devices {
			for _, id := range dev.GenerateIDS() {
				uuidResetMap[id] = struct{}{}
			}
		}
		containerReqDeviceIDs = append(containerReqDeviceIDs, ids)
	}

	resetUUIDList := make([]string, 0, len(uuidResetMap))
	for id := range uuidResetMap {
		resetUUIDList = append(resetUUIDList, id)
	}
	if err := p.resetAllocateDevicesByCommand(resetUUIDList); err != nil {
		return nil, err
	}

	for _, ids := range containerReqDeviceIDs {
		response, err := p.getAllocateResponse(ids)
		if err != nil {
			return nil, err
		}
		responses.ContainerResponses = append(responses.ContainerResponses, response)
	}

	klog.Infof("Allocate response: %v", responses)
	return responses, nil
}

func (p *iluvatarDevicePlugin) getAllocateResponse(requestIDs []string) (*pluginapi.ContainerAllocateResponse, error) {
	response := &pluginapi.ContainerAllocateResponse{
		Envs: make(map[string]string),
	}

	devices, err := p.resolveDevices(requestIDs)
	if err != nil {
		return nil, err
	}

	deviceIDs := p.getUniqueDeviceIDs(devices)

	if p.deviceListStrategies.AnyCDIEnabled() {
		if err := p.updateResponseForCDI(response, uuid.New().String(), deviceIDs...); err != nil {
			return nil, fmt.Errorf("failed to get allocate response for CDI: %v", err)
		}
	}

	response.Envs[config.ReplicaDevicesEnvVar] = strings.Join(requestIDs, ",")

	if p.deviceListStrategies.AllCDIEnabled() {
		return response, nil
	}

	if p.deviceListStrategies.Includes(config.DeviceListStrategyEnvVar) {
		response.Envs[config.DeviceListEnvVar] = strings.Join(deviceIDs, ",")
	}
	if p.deviceListStrategies.Includes(config.DeviceListStrategyVolumeMounts) {
		p.updateResponseForDeviceMounts(response, deviceIDs)
	}

	if p.passDeviceSpecs {
		p.appendDeviceSpecs(response, requestIDs, devices)
		response.Devices = append(response.Devices, p.allocateCommonDeviceSpecs()...)
	}
	return response, nil
}

// resolveDevices validates request IDs and returns unique physical devices in request order.
func (p *iluvatarDevicePlugin) resolveDevices(requestIDs []string) ([]*gpuallocator.Device, error) {
	seen := make(map[string]bool)
	var devices []*gpuallocator.Device
	for _, id := range requestIDs {
		if !p.devSet.DeviceExist(id) {
			return nil, fmt.Errorf("Invalid allocation request for '%s': unknown device: %s", ResourceName, id)
		}
		prefix := gpuallocator.Alias(id).Prefix()
		if seen[prefix] {
			continue
		}
		seen[prefix] = true
		devices = append(devices, p.devSet.Devices[prefix])
	}
	return devices, nil
}

func (p *iluvatarDevicePlugin) isFullAllocation(requestIDs []string) bool {
	return p.devSet.Replicas == 0 && len(requestIDs) == len(p.devSet.Devices)
}

func (p *iluvatarDevicePlugin) getUniqueDeviceIDs(devices []*gpuallocator.Device) []string {
	type deviceID struct {
		index uint
		uuid  string
	}

	var ids []deviceID
	for _, dev := range devices {
		for _, chip := range dev.Chips {
			ids = append(ids, deviceID{index: chip.Index, uuid: chip.UUID})
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		return ids[i].index < ids[j].index
	})

	seen := make(map[string]bool)
	var out []string
	for _, id := range ids {
		value := id.uuid
		if p.deviceIDStrategy == config.DeviceIDStrategyIndex {
			value = strconv.Itoa(int(id.index))
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func (p *iluvatarDevicePlugin) appendDeviceSpecs(response *pluginapi.ContainerAllocateResponse, requestIDs []string, devices []*gpuallocator.Device) {
	if p.isFullAllocation(requestIDs) {
		var devMinors []int
		for _, device := range p.devSet.Devices {
			for _, chip := range device.Chips {
				devMinors = append(devMinors, int(chip.Minor))
			}
		}
		sort.Ints(devMinors)
		for i, minor := range devMinors {
			klog.Infof("minor: %d, index: %d", minor, i)
			d := pluginapi.DeviceSpec{
				HostPath:      config.HostPathPrefix + config.DeviceName + strconv.Itoa(minor),
				ContainerPath: config.ContainerPathPrefix + config.DeviceName + strconv.Itoa(i),
				Permissions:   "rw",
			}
			response.Devices = append(response.Devices, &d)
		}
		return
	}

	for _, dev := range devices {
		response.Devices = append(response.Devices, dev.GenerateSpecList()...)
	}
}

func (p *iluvatarDevicePlugin) updateResponseForCDI(response *pluginapi.ContainerAllocateResponse, responseID string, deviceIDs ...string) error {
	var devices []string
	for _, id := range deviceIDs {
		devices = append(devices, p.cdiHandler.QualifiedName(config.DefaultCDIClass, id))
	}
	devices = append(devices, p.cdiHandler.AdditionalDevices()...)
	if len(devices) == 0 {
		return nil
	}

	if p.deviceListStrategies.Includes(config.DeviceListStrategyCDIAnnotations) {
		annotations, err := p.getCDIDeviceAnnotations(responseID, devices...)
		if err != nil {
			return err
		}
		response.Annotations = annotations
	}
	if p.deviceListStrategies.Includes(config.DeviceListStrategyCDICRI) {
		for _, device := range devices {
			response.CDIDevices = append(response.CDIDevices, &pluginapi.CDIDevice{Name: device})
		}
	}
	return nil
}

func (p *iluvatarDevicePlugin) getCDIDeviceAnnotations(id string, devices ...string) (map[string]string, error) {
	annotations, err := cdiapi.UpdateAnnotations(map[string]string{}, "ix-device-plugin", id, devices)
	if err != nil {
		return nil, fmt.Errorf("failed to add CDI annotations: %v", err)
	}
	if p.cdiAnnotationPrefix == config.DefaultCDIAnnotationPrefix {
		return annotations, nil
	}
	updated := make(map[string]string)
	for k, v := range annotations {
		newKey := p.cdiAnnotationPrefix + strings.TrimPrefix(k, config.DefaultCDIAnnotationPrefix)
		updated[newKey] = v
	}
	return updated, nil
}

func (p *iluvatarDevicePlugin) updateResponseForDeviceMounts(response *pluginapi.ContainerAllocateResponse, deviceIDs []string) {
	response.Envs[config.DeviceListEnvVar] = config.DeviceListAsVolumeMountsContainerPathRoot
	for _, id := range deviceIDs {
		response.Mounts = append(response.Mounts, &pluginapi.Mount{
			HostPath:      config.DeviceListAsVolumeMountsHostPath,
			ContainerPath: filepath.Join(config.DeviceListAsVolumeMountsContainerPathRoot, id),
		})
	}
}

func (p *iluvatarDevicePlugin) allocateCommonDeviceSpecs() []*pluginapi.DeviceSpec {
	commonDevices := []string{
		"/dev/itrctl",
	}

	var specs []*pluginapi.DeviceSpec
	for _, dev := range commonDevices {
		if _, err := os.Stat(dev); err != nil {
			klog.Warningf("Control device %s not found on host, skipping mount", dev)
			continue
		}
		spec := &pluginapi.DeviceSpec{
			ContainerPath: dev,
			HostPath:      dev,
			Permissions:   "rw",
		}
		specs = append(specs, spec)
	}

	return specs
}
