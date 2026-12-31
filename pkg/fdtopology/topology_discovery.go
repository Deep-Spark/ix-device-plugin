package fdtopology

import (
	"sort"

	goixml "gitee.com/deep-spark/go-ixml/pkg/ixml"
	topologyv1alpha1 "gitee.com/deep-spark/ix-device-plugin/pkg/api/v1alpha1"
	"gitee.com/deep-spark/ix-device-plugin/pkg/ixml"

	"k8s.io/klog/v2"
)

func discoverNodeTopologySpec(nodeName string) (topologyv1alpha1.NodeTopologySpec, error) {
	if err := ixml.Init(); err != nil {
		return topologyv1alpha1.NodeTopologySpec{}, err
	}
	defer func() {
		if err := ixml.Shutdown(); err != nil {
			klog.Errorf("failed to shutdown ixml while collecting topology: %v", err)
		}
	}()

	numaIDs := discoverAllNUMANodes()

	switchesByNUMA, switchesByBDF, err := discoverPCIESwitches()
	if err != nil {
		return topologyv1alpha1.NodeTopologySpec{}, err
	}
	numaIDs = mergeNUMAIDs(numaIDs, switchesByNUMA)

	gpus, gpuAttachments, allGPUIds, allGPUDevices, err := collectAllGPUs()
	if err != nil {
		return topologyv1alpha1.NodeTopologySpec{}, err
	}
	for _, gpu := range gpuAttachments {
		switchBDF := findOwningPCIESwitchBDF(gpu.BDF, switchesByBDF)
		if switchBDF == "" {
			klog.Warningf("cannot map gpu %d to any PEX switch from bdf %s", gpu.ID, gpu.BDF)
			continue
		}
		switchesByBDF[switchBDF].Devices.GPUs = append(switchesByBDF[switchBDF].Devices.GPUs, gpu.ID)
	}

	nicDevices, nicAttachments := collectAllRDMANICs()
	for _, nic := range nicAttachments {
		switchBDF := findOwningPCIESwitchBDF(nic.BDF, switchesByBDF)
		if switchBDF == "" {
			klog.Warningf("cannot map rdma nic %s to any PEX switch from bdf %s", nic.ID, nic.BDF)
			continue
		}
		switchesByBDF[switchBDF].Devices.NICs = append(switchesByBDF[switchBDF].Devices.NICs, nic.ID)
	}

	numaNodes := buildNUMANodes(numaIDs, switchesByNUMA)

	spec := topologyv1alpha1.NodeTopologySpec{
		NodeName: nodeName,
		Devices: topologyv1alpha1.NodeDevices{
			GPUs: gpus,
			NICs: nicDevices,
		},
		NUMANodes: numaNodes,
	}

	onSameBoardGroups, err := discoverOnSameBoardGroups(allGPUIds, allGPUDevices)
	if err != nil {
		klog.Errorf("failed to discover onSameBoard groups: %v", err)
	} else if len(onSameBoardGroups) > 0 {
		klog.Infof("Get GPU OnSameBoard Groups: %#v\n", onSameBoardGroups)
		spec.OnSameBoard = onSameBoardGroups
	}

	ixLinkGroups, err := discoverIXLinkGroups(allGPUIds, allGPUDevices)
	if err != nil {
		klog.Errorf("failed to discover ix link groups: %v", err)
		return spec, nil
	}
	if len(ixLinkGroups) > 0 {
		klog.Infof("Get GPU IX Link Groups: %#v\n", ixLinkGroups)
		spec.IXLinks = ixLinkGroups
	}

	// TODO: replace mock fabricInfo with real clusterUuid/cliqueid discovery go-ixml.
	spec.FabricInfo = mockFabricInfo(allGPUIds)
	return spec, nil
}

func mockFabricInfo(gpuIDs []int32) []topologyv1alpha1.FabricInfo {
	if len(gpuIDs) == 0 {
		return nil
	}
	const (
		mockClusterUUID = "supernode1"
		mockCliqueID    = "all-connected-domain1"
	)
	infos := make([]topologyv1alpha1.FabricInfo, 0, len(gpuIDs))
	for _, gpuID := range gpuIDs {
		infos = append(infos, topologyv1alpha1.FabricInfo{
			GPU:         gpuID,
			ClusterUUID: mockClusterUUID,
			CliqueID:    mockCliqueID,
		})
	}
	return infos
}

func collectAllGPUs() ([]topologyv1alpha1.GPUDevice, []gpuAttachment, []int32, map[int32]ixml.Device, error) {
	count, err := ixml.GetDeviceCount()
	if err != nil {
		return nil, nil, nil, nil, err
	}

	gpus := make([]topologyv1alpha1.GPUDevice, 0, count)
	attachments := make([]gpuAttachment, 0, count)
	allGPUIDs := make([]int32, 0, count)
	allGPUDevices := make(map[int32]ixml.Device, count)

	for idx := uint(0); idx < count; idx++ {
		dev, err := ixml.NewDeviceByIndex(idx)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		devIndex, err := dev.DeviceGetIndex()
		if err != nil {
			return nil, nil, nil, nil, err
		}
		health, err := dev.DeviceGetHealth()
		if err != nil {
			klog.Warningf("skip gpu %d because health status is unavailable: %v", devIndex, err)
			continue
		}
		if healthErrs := ixml.CheckDeviceError(health, dev); len(healthErrs) > 0 {
			klog.Warningf("skip unhealthy gpu %d: %v", devIndex, healthErrs)
			continue
		}
		devUUID, err := dev.DeviceGetUUID()
		if err != nil {
			return nil, nil, nil, nil, err
		}

		gpuID := int32(devIndex)
		gpus = append(gpus, topologyv1alpha1.GPUDevice{
			ID:   gpuID,
			UUID: devUUID,
		})
		allGPUIDs = append(allGPUIDs, gpuID)
		allGPUDevices[gpuID] = dev

		pciInfo, err := dev.DeviceGetPciInfo()
		if err != nil {
			klog.Warningf("cannot get pci info for gpu %d: %v", gpuID, err)
			continue
		}
		bdf := choosePCIBDF(pciInfo.BusIdLegacy, pciInfo.BusId)
		if bdf == "" {
			klog.Warningf("cannot parse pci bdf for gpu %d from bus IDs legacy=%q busid=%q", gpuID, pciInfo.BusIdLegacy, pciInfo.BusId)
			continue
		}
		attachments = append(attachments, gpuAttachment{
			ID:  gpuID,
			BDF: bdf,
		})
	}

	sort.Slice(gpus, func(i, j int) bool {
		return gpus[i].ID < gpus[j].ID
	})
	sort.Slice(allGPUIDs, func(i, j int) bool {
		return allGPUIDs[i] < allGPUIDs[j]
	})
	sort.Slice(attachments, func(i, j int) bool {
		return attachments[i].ID < attachments[j].ID
	})

	klog.Infof("Get all GPUs: %v\n", attachments)
	return gpus, attachments, allGPUIDs, allGPUDevices, nil
}

func discoverOnSameBoardGroups(allGPUIDs []int32, allGPUDevices map[int32]ixml.Device) ([][]int32, error) {
	if len(allGPUIDs) < 2 {
		return nil, nil
	}

	adjacency := map[int32][]int32{}
	for _, id := range allGPUIDs {
		adjacency[id] = []int32{}
	}

	for i := 0; i < len(allGPUIDs); i++ {
		id1 := allGPUIDs[i]
		dev1, ok := allGPUDevices[id1]
		if !ok {
			continue
		}
		for j := i + 1; j < len(allGPUIDs); j++ {
			id2 := allGPUIDs[j]
			dev2, ok := allGPUDevices[id2]
			if !ok {
				continue
			}
			err, onSameBoard := ixml.GetDeviceOnSameBoard(dev1, dev2)
			if err != nil {
				klog.Warningf("failed to query onSameBoard between gpu %d and gpu %d: %v", id1, id2, err)
				continue
			}
			if onSameBoard {
				adjacency[id1] = append(adjacency[id1], id2)
				adjacency[id2] = append(adjacency[id2], id1)
			}
		}
	}

	return connectedGPUGroups(allGPUIDs, adjacency), nil
}

func discoverIXLinkGroups(allGPUIDs []int32, allGPUDevices map[int32]ixml.Device) ([][]int32, error) {
	if len(allGPUIDs) < 2 {
		return nil, nil
	}

	adjacency := map[int32][]int32{}
	for _, id := range allGPUIDs {
		adjacency[id] = []int32{}
	}

	for i := 0; i < len(allGPUIDs); i++ {
		id1 := allGPUIDs[i]
		dev1, ok := allGPUDevices[id1]
		if !ok {
			continue
		}
		for j := i + 1; j < len(allGPUIDs); j++ {
			id2 := allGPUIDs[j]
			dev2, ok := allGPUDevices[id2]
			if !ok {
				continue
			}
			dev2Copy := dev2
			status, err := dev1.DeviceGetP2PStatus(&dev2Copy, goixml.P2P_CAPS_INDEX_NVLINK)
			if err != nil {
				klog.Warningf("failed to query ixlink p2p status between gpu %d and gpu %d: %v", id1, id2, err)
				continue
			}
			if status == goixml.P2P_STATUS_OK {
				adjacency[id1] = append(adjacency[id1], id2)
				adjacency[id2] = append(adjacency[id2], id1)
			}
		}
	}

	return connectedGPUGroups(allGPUIDs, adjacency), nil
}

// connectedGPUGroups returns sorted connected components with size > 1.
func connectedGPUGroups(allGPUIDs []int32, adjacency map[int32][]int32) [][]int32 {
	visited := map[int32]bool{}
	groups := make([][]int32, 0)
	for _, id := range allGPUIDs {
		if visited[id] {
			continue
		}
		queue := []int32{id}
		visited[id] = true
		component := make([]int32, 0, 2)
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			component = append(component, curr)
			for _, next := range adjacency[curr] {
				if visited[next] {
					continue
				}
				visited[next] = true
				queue = append(queue, next)
			}
		}
		if len(component) > 1 {
			sort.Slice(component, func(i, j int) bool {
				return component[i] < component[j]
			})
			groups = append(groups, component)
		}
	}
	return groups
}
