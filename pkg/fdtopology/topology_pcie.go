package fdtopology

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	topologyv1alpha1 "gitee.com/deep-spark/ix-device-plugin/pkg/api/v1alpha1"

	"k8s.io/klog/v2"
)

func discoverAllNUMANodes() []int {
	entries, err := os.ReadDir(sysNodeDir)
	if err != nil {
		klog.Warningf("failed to list numa nodes in %q: %v", sysNodeDir, err)
		return nil
	}

	numaSet := make(map[int]struct{}, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "node") {
			continue
		}
		nodeID, err := strconv.Atoi(strings.TrimPrefix(name, "node"))
		if err != nil {
			continue
		}
		numaSet[nodeID] = struct{}{}
	}

	numaIDs := make([]int, 0, len(numaSet))
	for id := range numaSet {
		numaIDs = append(numaIDs, id)
	}
	sort.Ints(numaIDs)
	return numaIDs
}

func discoverPCIESwitches() (map[int][]*PCIESwitch, map[string]*PCIESwitch, error) {
	entries, err := os.ReadDir(pciDevicesDir)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list pci devices in %q: %w", pciDevicesDir, err)
	}

	seeds := make(map[string]PCIESwitchSeed)
	for _, entry := range entries {
		bdf, ok := normalizePCIBDF(entry.Name())
		if !ok {
			continue
		}
		if !isPhysicalPCIESwitchBridge(bdf) {
			continue
		}

		numaID := readNUMANode(filepath.Join(pciDevicesDir, bdf, "numa_node"))
		seeds[bdf] = PCIESwitchSeed{
			BDF:       bdf,
			ParentBDF: getParentPCIBDF(bdf),
			NUMA:      numaID,
		}
	}

	switchesByNUMA := map[int][]*PCIESwitch{}
	switchesByBDF := map[string]*PCIESwitch{}
	if len(seeds) == 0 {
		return switchesByNUMA, switchesByBDF, nil
	}

	// only save the root switches
	rootBDFs := make([]string, 0, len(seeds))
	for bdf, seed := range seeds {
		if _, ok := seeds[seed.ParentBDF]; !ok {
			rootBDFs = append(rootBDFs, bdf)
		}
	}
	if len(rootBDFs) == 0 {
		for bdf := range seeds {
			rootBDFs = append(rootBDFs, bdf)
		}
	}
	sort.Strings(rootBDFs)

	switchesTrace := make([]*PCIESwitch, 0, len(rootBDFs))
	for _, bdf := range rootBDFs {
		seed := seeds[bdf]
		// switchesByBDF and switchesByNUMA reference the same PCIESwitch pointer object
		sw := &PCIESwitch{
			BDF:  seed.BDF,
			Name: formatPCIESwitchName(seed.BDF),
			NUMA: seed.NUMA,
		}
		switchesTrace = append(switchesTrace, sw)
		switchesByBDF[sw.BDF] = sw
		if sw.NUMA < 0 {
			klog.Warningf("skip grouping PEX switch %s because numa node is unavailable", sw.BDF)
			continue
		}
		switchesByNUMA[sw.NUMA] = append(switchesByNUMA[sw.NUMA], sw)
	}

	switchesTraceBytes, _ := json.Marshal(switchesTrace)
	klog.Infof("Get all candidate PCIESwitches: %s\n", string(switchesTraceBytes))

	for _, switches := range switchesByNUMA {
		sort.Slice(switches, func(i, j int) bool {
			return switches[i].BDF < switches[j].BDF
		})
	}
	return switchesByNUMA, switchesByBDF, nil
}

func mergeNUMAIDs(numaIDs []int, switchesByNUMA map[int][]*PCIESwitch) []int {
	seen := map[int]struct{}{}
	for _, id := range numaIDs {
		seen[id] = struct{}{}
	}
	for id := range switchesByNUMA {
		seen[id] = struct{}{}
	}
	merged := make([]int, 0, len(seen))
	for id := range seen {
		merged = append(merged, id)
	}
	sort.Ints(merged)
	klog.Infof("Get NUMA IDs: %v\n", merged)
	return merged
}

func buildNUMANodes(numaIDs []int, switchesByNUMA map[int][]*PCIESwitch) []topologyv1alpha1.NUMANode {
	nodes := make([]topologyv1alpha1.NUMANode, 0, len(numaIDs))
	for _, numaID := range numaIDs {
		switches := switchesByNUMA[numaID]
		pcieSwitches := make([]topologyv1alpha1.PCIESwitch, 0, len(switches))
		for _, sw := range switches {
			gpus := uniqueInt32(sw.Devices.GPUs)
			nics := uniqueString(sw.Devices.NICs)
			sort.Slice(gpus, func(i, j int) bool {
				return gpus[i] < gpus[j]
			})
			sort.Strings(nics)

			if len(gpus) == 0 && len(nics) == 0 {
				klog.Warningf("skip grouping PEX switch %s because no GPUs or NICs", sw.BDF)
				continue
			}

			pcieSwitches = append(pcieSwitches, topologyv1alpha1.PCIESwitch{
				Name: sw.Name,
				Devices: topologyv1alpha1.SwitchDevices{
					GPUs: gpus,
					NICs: nics,
				},
			})
		}

		if len(pcieSwitches) == 0 {
			continue
		}

		nodes = append(nodes, topologyv1alpha1.NUMANode{
			ID:           int32(numaID),
			PCIESwitches: pcieSwitches,
		})
	}
	return nodes
}

func findOwningPCIESwitchBDF(deviceBDF string, switchesByBDF map[string]*PCIESwitch) string {
	current, ok := normalizePCIBDF(deviceBDF)
	if !ok {
		return ""
	}

	visited := map[string]struct{}{}
	for current != "" {
		if _, ok := switchesByBDF[current]; ok {
			return current
		}

		parent := getParentPCIBDF(current)
		if parent == "" {
			return ""
		}
		if _, seen := visited[parent]; seen {
			return ""
		}
		visited[parent] = struct{}{}
		current = parent
	}
	return ""
}

func getParentPCIBDF(bdf string) string {
	resolved, err := filepath.EvalSymlinks(filepath.Join(pciDevicesDir, bdf))
	if err != nil {
		return ""
	}

	parentPath := filepath.Dir(resolved)
	for parentPath != "" && parentPath != "/" {
		base := filepath.Base(parentPath)
		if parentBDF, ok := normalizePCIBDF(base); ok {
			return parentBDF
		}
		next := filepath.Dir(parentPath)
		if next == parentPath {
			break
		}
		parentPath = next
	}
	return ""
}

func isPhysicalPCIESwitchBridge(bdf string) bool {
	classCode, err := readSysfsValue(filepath.Join(pciDevicesDir, bdf, "class"))
	if err != nil {
		return false
	}
	if !strings.HasPrefix(classCode, pciBridgeClassPrefix) {
		return false
	}
	return true
}

func readNUMANode(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return -1
	}

	value := strings.TrimSpace(string(raw))
	numaID, err := strconv.Atoi(value)
	if err != nil {
		return -1
	}

	return numaID
}
