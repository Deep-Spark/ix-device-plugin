/*
 * Copyright (c) 2026, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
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

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// NodeTopologySpec defines the desired topology state for one node.
type NodeTopologySpec struct {
	NodeName    string       `json:"nodeName"`
	Devices     NodeDevices  `json:"devices"`
	NUMANodes   []NUMANode   `json:"numaNodes,omitempty"`
	OnSameBoard [][]int32    `json:"onSameBoard,omitempty"`
	IXLinks     [][]int32    `json:"ixlinks,omitempty"`
	FabricInfo  []FabricInfo `json:"fabricInfo,omitempty"`
}

// NodeDevices contains all discovered devices for a node.
type NodeDevices struct {
	GPUs []GPUDevice `json:"gpus,omitempty"`
	NICs []NICDevice `json:"nics,omitempty"`
}

// GPUDevice describes one GPU identifier tuple.
type GPUDevice struct {
	ID   int32  `json:"id"`
	UUID string `json:"uuid"`
}

// NICDevice describes one RDMA NIC and its bound network interfaces.
type NICDevice struct {
	ID                string             `json:"id"`
	RDMADevice        string             `json:"rdmaDevice"`
	NetworkInterfaces []NetworkInterface `json:"networkInterfaces,omitempty"`
}

// NetworkInterface describes one Linux network interface bound to RDMA device.
type NetworkInterface struct {
	Name     string     `json:"name"`
	MTU      int32      `json:"mtu"`
	IPv4     []IPv4Info `json:"ipv4,omitempty"`
	RDMAPort *RDMAPort  `json:"rdmaPort,omitempty"`
}

// RDMAPort describes the RDMA port bound to a network interface.
type RDMAPort struct {
	Number              int32  `json:"number"`
	State               string `json:"state"`
	ActiveLinkSpeedMbps int32  `json:"activeLinkSpeedMbps"`
}

// IPv4Info describes one IPv4 address and its network CIDR.
type IPv4Info struct {
	Address     string `json:"address"`
	NetworkCIDR string `json:"networkCIDR"`
}

// NUMANode describes one NUMA partition and its attached PCIe switches.
type NUMANode struct {
	ID           int32        `json:"id"`
	PCIESwitches []PCIESwitch `json:"pcieSwitches,omitempty"`
}

// PCIESwitch describes one PCIe switch and its attached devices.
type PCIESwitch struct {
	Name    string        `json:"name"`
	Devices SwitchDevices `json:"devices"`
}

// SwitchDevices describes device ids attached to a PCIe switch.
type SwitchDevices struct {
	GPUs []int32  `json:"gpus,omitempty"`
	NICs []string `json:"nics,omitempty"`
}

// FabricInfo describes supernode full-mesh fabric identity for one GPU.
// GPUs with the same clusterUuid and cliqueid belong to one full-mesh domain.
type FabricInfo struct {
	GPU         int32  `json:"gpu"`
	ClusterUUID string `json:"clusterUuid"`
	CliqueID    string `json:"cliqueid"`
}

// NodeTopologyStatus defines observed state for topology reporting.
type NodeTopologyStatus struct {
	// LastUpdated records when controller/reporter last refreshed this object.
	LastUpdated *metav1.Time `json:"lastUpdated,omitempty"`
	// Conditions follows Kubernetes API conventions.
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status
//+kubebuilder:resource:path=nodetopologies,scope=Cluster,shortName=nt

// NodeTopology is the Schema for the nodetopologies API.
type NodeTopology struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   NodeTopologySpec   `json:"spec,omitempty"`
	Status NodeTopologyStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true

// NodeTopologyList contains a list of NodeTopology.
type NodeTopologyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []NodeTopology `json:"items"`
}

func init() {
	SchemeBuilder.Register(&NodeTopology{}, &NodeTopologyList{})
}
