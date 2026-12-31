package fdtopology

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	topologyv1alpha1 "gitee.com/deep-spark/ix-device-plugin/pkg/api/v1alpha1"

	"k8s.io/klog/v2"
)

var (
	rdmaPortStatePattern = regexp.MustCompile(`(?i)(?:\d+\s*:\s*)?([A-Za-z_]+)`)
	rdmaPortRatePattern  = regexp.MustCompile(`(?i)^\s*([0-9]+(?:\.[0-9]+)?)\s*(Gb/sec|Gbps|Gbit/s|Mb/sec|Mbps|Mbit/s|Kb/sec|Kbps|Kbit/s)?(?:\s*\(.*\))?\s*$`)
)

func collectAllRDMANICs() ([]topologyv1alpha1.NICDevice, []rdmaAttachment) {
	nics := make([]rdmaMeta, 0)

	rdmaEntries, err := os.ReadDir(rdmaClassDir)
	if err != nil {
		klog.Errorf("failed to list rdma devices in %q: %v", rdmaClassDir, err)
		return nil, nil
	}

	for _, rdmaEntry := range rdmaEntries {
		rdmaName := rdmaEntry.Name()
		devicePath := filepath.Join(rdmaClassDir, rdmaName, "device")

		realPath, err := filepath.EvalSymlinks(devicePath)
		if err != nil {
			klog.Warningf("cannot resolve symlink for rdma device %s: %v", rdmaName, err)
			continue
		}

		bdf, ok := normalizePCIBDF(filepath.Base(realPath))
		if !ok {
			klog.Warningf("cannot parse pci bdf for rdma device %s from path %s", rdmaName, realPath)
			continue
		}
		nics = append(nics, rdmaMeta{
			devName:    rdmaName,
			bdf:        bdf,
			interfaces: collectRDMANetworkInterfaces(rdmaName),
		})
	}

	sort.Slice(nics, func(i, j int) bool {
		if nics[i].devName == nics[j].devName {
			return nics[i].bdf < nics[j].bdf
		}
		return nics[i].devName < nics[j].devName
	})

	nicDevices := make([]topologyv1alpha1.NICDevice, 0, len(nics))
	attachments := make([]rdmaAttachment, 0, len(nics))
	for idx, nic := range nics {
		nicID := fmt.Sprintf("rdma_nic_%d", idx)
		networkInterfaces := make([]topologyv1alpha1.NetworkInterface, 0, len(nic.interfaces))
		for _, iface := range nic.interfaces {
			ipv4 := make([]topologyv1alpha1.IPv4Info, 0, len(iface.ipv4))
			for _, ip := range iface.ipv4 {
				ipv4 = append(ipv4, topologyv1alpha1.IPv4Info{
					Address:     ip.address,
					NetworkCIDR: ip.cidr,
				})
			}
			ni := topologyv1alpha1.NetworkInterface{
				Name: iface.name,
				MTU:  iface.mtu,
				IPv4: ipv4,
			}
			if iface.rdmaPort != nil {
				ni.RDMAPort = &topologyv1alpha1.RDMAPort{
					Number:              iface.rdmaPort.number,
					State:               iface.rdmaPort.state,
					ActiveLinkSpeedMbps: iface.rdmaPort.activeLinkSpeedMbps,
				}
			}
			networkInterfaces = append(networkInterfaces, ni)
		}

		nicDevices = append(nicDevices, topologyv1alpha1.NICDevice{
			ID:                nicID,
			RDMADevice:        nic.devName,
			NetworkInterfaces: networkInterfaces,
		})
		attachments = append(attachments, rdmaAttachment{
			ID:  nicID,
			BDF: nic.bdf,
		})
	}

	klog.Infof("Get all RDMA NICs: %v\n", attachments)
	return nicDevices, attachments
}

func collectRDMANetworkInterfaces(rdmaName string) []rdmaInterfaceMeta {
	netDir := filepath.Join(rdmaClassDir, rdmaName, "device", "net")
	entries, err := os.ReadDir(netDir)
	if err != nil {
		klog.Warningf("failed to list network interfaces for rdma device %s: %v", rdmaName, err)
		return nil
	}

	ifaceToPort := mapIfaceToRDMAPort(rdmaName)
	interfaces := make([]rdmaInterfaceMeta, 0, len(entries))
	for _, entry := range entries {
		ifaceName := entry.Name()
		meta := rdmaInterfaceMeta{
			name: ifaceName,
			mtu:  readInterfaceMTU(ifaceName),
			ipv4: collectInterfaceIPv4(ifaceName),
		}
		if portNum, ok := ifaceToPort[ifaceName]; ok {
			if port := collectRDMAPort(rdmaName, portNum); port != nil {
				meta.rdmaPort = port
			}
		} else if portNum, ok := resolvePortFromDevPort(ifaceName); ok {
			if port := collectRDMAPort(rdmaName, portNum); port != nil {
				meta.rdmaPort = port
			}
		} else {
			klog.Warningf("cannot resolve rdma port for interface %s on device %s", ifaceName, rdmaName)
		}
		interfaces = append(interfaces, meta)
	}

	sort.Slice(interfaces, func(i, j int) bool {
		return interfaces[i].name < interfaces[j].name
	})
	return interfaces
}

// mapIfaceToRDMAPort builds netdev -> HCA port mapping from
// /sys/class/infiniband/<rdma>/ports/<n>/gid_attrs/ndevs/*.
func mapIfaceToRDMAPort(rdmaName string) map[string]int32 {
	result := make(map[string]int32)
	portsDir := filepath.Join(rdmaClassDir, rdmaName, "ports")
	portEntries, err := os.ReadDir(portsDir)
	if err != nil {
		klog.Warningf("failed to list ports for rdma device %s: %v", rdmaName, err)
		return result
	}

	for _, portEntry := range portEntries {
		portNum, err := strconv.Atoi(portEntry.Name())
		if err != nil {
			continue
		}
		ndevsDir := filepath.Join(portsDir, portEntry.Name(), "gid_attrs", "ndevs")
		ndevEntries, err := os.ReadDir(ndevsDir)
		if err != nil {
			continue
		}
		for _, ndevEntry := range ndevEntries {
			raw, err := os.ReadFile(filepath.Join(ndevsDir, ndevEntry.Name()))
			if err != nil {
				continue
			}
			ifaceName := strings.TrimSpace(trimTrailingNewline(raw))
			if ifaceName == "" || ifaceName == "(null)" {
				continue
			}
			if existing, ok := result[ifaceName]; ok && existing != int32(portNum) {
				klog.Warningf("interface %s maps to multiple rdma ports on %s: %d and %d", ifaceName, rdmaName, existing, portNum)
				continue
			}
			result[ifaceName] = int32(portNum)
		}
	}
	return result
}

// resolvePortFromDevPort falls back to netdev sysfs dev_port + 1
// (kernel stores 0-based port index there for many RDMA NICs).
func resolvePortFromDevPort(ifaceName string) (int32, bool) {
	raw, err := os.ReadFile(filepath.Join(netClassDir, ifaceName, "dev_port"))
	if err != nil {
		return 0, false
	}
	value, err := strconv.Atoi(strings.TrimSpace(trimTrailingNewline(raw)))
	if err != nil || value < 0 {
		return 0, false
	}
	return int32(value + 1), true
}

func collectRDMAPort(rdmaName string, portNum int32) *rdmaPortMeta {
	portDir := filepath.Join(rdmaClassDir, rdmaName, "ports", strconv.Itoa(int(portNum)))
	stateRaw, err := os.ReadFile(filepath.Join(portDir, "state"))
	if err != nil {
		klog.Warningf("failed to read state for rdma device %s port %d: %v", rdmaName, portNum, err)
		return nil
	}
	state, ok := parseRDMAPortState(string(trimTrailingNewline(stateRaw)))
	if !ok {
		klog.Warningf("failed to parse state %q for rdma device %s port %d", string(stateRaw), rdmaName, portNum)
		return nil
	}

	rateRaw, err := os.ReadFile(filepath.Join(portDir, "rate"))
	if err != nil {
		klog.Warningf("failed to read rate for rdma device %s port %d: %v", rdmaName, portNum, err)
		return nil
	}
	speedMbps, ok := parseRDMAPortRateMbps(string(trimTrailingNewline(rateRaw)))
	if !ok {
		klog.Warningf("failed to parse rate %q for rdma device %s port %d", string(rateRaw), rdmaName, portNum)
		return nil
	}

	return &rdmaPortMeta{
		number:              portNum,
		state:               state,
		activeLinkSpeedMbps: speedMbps,
	}
}

func parseRDMAPortState(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}

	// Broadcom bnxt_re reports a bare IB port-state code (e.g. "1", "4").
	if code, err := strconv.Atoi(trimmed); err == nil {
		return mapIBPortStateCode(code)
	}

	matches := rdmaPortStatePattern.FindStringSubmatch(trimmed)
	if len(matches) < 2 {
		return "", false
	}
	state := strings.ToUpper(matches[1])
	switch state {
	case "ACTIVE", "DOWN", "INIT", "ARMED", "NOP", "UNKNOWN", "ACTIVE_DEFER":
		return state, true
	default:
		if state != "" {
			return state, true
		}
		return "", false
	}
}

func mapIBPortStateCode(code int) (string, bool) {
	switch code {
	case 0:
		return "NOP", true
	case 1:
		return "DOWN", true
	case 2:
		return "INIT", true
	case 3:
		return "ARMED", true
	case 4:
		return "ACTIVE", true
	case 5:
		return "ACTIVE_DEFER", true
	default:
		return "", false
	}
}

func parseRDMAPortRateMbps(raw string) (int32, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	matches := rdmaPortRatePattern.FindStringSubmatch(trimmed)
	if len(matches) < 2 {
		return 0, false
	}
	value, err := strconv.ParseFloat(matches[1], 64)
	if err != nil {
		return 0, false
	}

	unit := ""
	if len(matches) > 2 {
		unit = strings.ToLower(matches[2])
	}
	var mbps float64
	switch unit {
	case "", "gb/sec", "gbps", "gbit/s":
		mbps = value * 1000
	case "mb/sec", "mbps", "mbit/s":
		mbps = value
	case "kb/sec", "kbps", "kbit/s":
		mbps = value / 1000
	default:
		return 0, false
	}
	if mbps <= 0 {
		return 0, false
	}
	return int32(mbps + 0.5), true
}

func readInterfaceMTU(ifaceName string) int32 {
	mtuPath := filepath.Join(netClassDir, ifaceName, "mtu")
	raw, err := os.ReadFile(mtuPath)
	if err != nil {
		klog.Warningf("failed to read mtu for interface %s: %v", ifaceName, err)
		return 0
	}

	value, err := strconv.Atoi(string(trimTrailingNewline(raw)))
	if err != nil {
		klog.Warningf("failed to parse mtu %q for interface %s: %v", string(raw), ifaceName, err)
		return 0
	}
	return int32(value)
}

// pod need network access to the host network namespace to collect the interface IPv4 addresses.
// so we need to run the pod with hostNetwork: true.
func collectInterfaceIPv4(ifaceName string) []interfaceIPv4Meta {
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil {
		klog.Warningf("failed to get interface by name %s: %v", ifaceName, err)
		return nil
	}

	addrs, err := iface.Addrs()
	if err != nil {
		klog.Warningf("failed to list addresses for interface %s: %v", ifaceName, err)
		return nil
	}

	ipv4List := make([]interfaceIPv4Meta, 0, len(addrs))
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet == nil {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil {
			continue
		}
		networkIP := append(net.IP(nil), ip4...)
		networkIP = networkIP.Mask(ipNet.Mask)
		ipv4List = append(ipv4List, interfaceIPv4Meta{
			address: ip4.String(),
			cidr: (&net.IPNet{
				IP:   networkIP,
				Mask: ipNet.Mask,
			}).String(),
		})
	}

	sort.Slice(ipv4List, func(i, j int) bool {
		if ipv4List[i].address == ipv4List[j].address {
			return ipv4List[i].cidr < ipv4List[j].cidr
		}
		return ipv4List[i].address < ipv4List[j].address
	})
	return ipv4List
}

func trimTrailingNewline(raw []byte) string {
	for len(raw) > 0 && (raw[len(raw)-1] == '\n' || raw[len(raw)-1] == '\r') {
		raw = raw[:len(raw)-1]
	}
	return string(raw)
}
