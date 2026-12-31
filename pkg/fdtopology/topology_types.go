package fdtopology

import (
	"regexp"

	topologyv1alpha1 "gitee.com/deep-spark/ix-device-plugin/pkg/api/v1alpha1"
)

const (
	pciBridgeClassPrefix = "0x060400"
)

// Paths are package vars so unit tests can inject a fake sysfs tree.
var (
	rdmaClassDir  = "/sys/class/infiniband"
	netClassDir   = "/sys/class/net"
	pciDevicesDir = "/sys/bus/pci/devices"
	sysNodeDir    = "/sys/devices/system/node"
)

var (
	pciBDFPattern        = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$`)
	pciBDFExtractPattern = regexp.MustCompile(`([0-9a-f]{4}|[0-9a-f]{8}):[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]`)
)

type gpuAttachment struct {
	ID  int32
	BDF string
}

type rdmaAttachment struct {
	ID  string
	BDF string
}

type rdmaMeta struct {
	devName    string
	bdf        string
	interfaces []rdmaInterfaceMeta
}

type rdmaInterfaceMeta struct {
	name     string
	mtu      int32
	ipv4     []interfaceIPv4Meta
	rdmaPort *rdmaPortMeta
}

type rdmaPortMeta struct {
	number              int32
	state               string
	activeLinkSpeedMbps int32
}

type interfaceIPv4Meta struct {
	address string
	cidr    string
}

type PCIESwitch struct {
	BDF     string
	Name    string
	NUMA    int
	Devices topologyv1alpha1.SwitchDevices
}

type PCIESwitchSeed struct {
	BDF       string
	ParentBDF string
	NUMA      int
}
