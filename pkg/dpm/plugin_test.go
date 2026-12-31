package dpm

import (
	"context"
	"strings"
	"testing"

	"gitee.com/deep-spark/ix-device-plugin/pkg/cdi"
	"gitee.com/deep-spark/ix-device-plugin/pkg/config"
	"gitee.com/deep-spark/ix-device-plugin/pkg/gpuallocator"
	"gitee.com/deep-spark/ix-device-plugin/pkg/kube"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	pluginapi "k8s.io/kubelet/pkg/apis/deviceplugin/v1beta1"
)

type fakeCDI struct{}

func (f fakeCDI) CreateSpecFile() error { return nil }
func (f fakeCDI) QualifiedName(class, id string) string {
	return "k8s.device-plugin.iluvatar.com/" + class + "=" + id
}
func (f fakeCDI) AdditionalDevices() []string { return nil }

var _ cdi.Interface = fakeCDI{}

func testPlugin(t *testing.T, strategies []string) *iluvatarDevicePlugin {
	t.Helper()
	s, err := config.NewDeviceListStrategies(strategies)
	if err != nil {
		t.Fatal(err)
	}
	dev := &gpuallocator.Device{
		UUID:  "GPU-aaa",
		Chips: map[string]*gpuallocator.Chip{"GPU-aaa": {UUID: "GPU-aaa", Index: 0, Minor: 0}},
	}
	dev.Exposed = []*gpuallocator.ReplicaDevice{
		{Device: pluginapi.Device{ID: "GPU-aaa"}, Parent: dev},
		{Device: pluginapi.Device{ID: "GPU-aaa::1"}, Parent: dev},
	}
	return &iluvatarDevicePlugin{
		iluvatarDevice: iluvatarDevice{
			devSet: &gpuallocator.DeviceSet{
				Devices: map[string]*gpuallocator.Device{"GPU-aaa": dev},
				Cfg:     &config.Config{},
			},
		},
		deviceListStrategies: s,
		deviceIDStrategy:     config.DeviceIDStrategyUUID,
		cdiHandler:           fakeCDI{},
		cdiAnnotationPrefix:  config.DefaultCDIAnnotationPrefix,
	}
}

func TestAllocateEnvvarOnly(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar})
	resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := resp.ContainerResponses[0]
	if got.Envs["IX_VISIBLE_DEVICES"] != "GPU-aaa" {
		t.Fatalf("env: %+v", got.Envs)
	}
	if got.Envs["IX_REPLICA_DEVICES"] != "GPU-aaa" {
		t.Fatalf("replica env: %+v", got.Envs)
	}
	if len(got.CDIDevices) != 0 {
		t.Fatalf("unexpected CDI devices: %+v", got.CDIDevices)
	}
	if len(got.Devices) != 0 {
		t.Fatalf("default envvar must not pass DeviceSpecs: %+v", got.Devices)
	}
}

func TestAllocateEnvvarIndexStrategy(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar})
	p.deviceIDStrategy = config.DeviceIDStrategyIndex
	resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := resp.ContainerResponses[0]
	if got.Envs[config.DeviceListEnvVar] != "0" {
		t.Fatalf("env: %+v", got.Envs)
	}
	if got.Envs[config.ReplicaDevicesEnvVar] != "GPU-aaa" {
		t.Fatalf("replica env: %+v", got.Envs)
	}
}

func TestAllocateVolumeMounts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		strategy   string
		expectedID string
	}{
		{name: "uuid", strategy: config.DeviceIDStrategyUUID, expectedID: "GPU-aaa"},
		{name: "index", strategy: config.DeviceIDStrategyIndex, expectedID: "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPlugin(t, []string{config.DeviceListStrategyVolumeMounts})
			p.deviceIDStrategy = tc.strategy
			resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
				ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
			})
			if err != nil {
				t.Fatal(err)
			}
			got := resp.ContainerResponses[0]
			if got.Envs[config.DeviceListEnvVar] != config.DeviceListAsVolumeMountsContainerPathRoot {
				t.Fatalf("env: %+v", got.Envs)
			}
			if len(got.Mounts) != 1 {
				t.Fatalf("mounts: %+v", got.Mounts)
			}
			mount := got.Mounts[0]
			if mount.HostPath != config.DeviceListAsVolumeMountsHostPath ||
				mount.ContainerPath != config.DeviceListAsVolumeMountsContainerPathRoot+"/"+tc.expectedID {
				t.Fatalf("mount: %+v", mount)
			}
		})
	}
}

func TestAllocateEnvvarAndVolumeMounts(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar, config.DeviceListStrategyVolumeMounts})
	resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := resp.ContainerResponses[0]
	if got.Envs[config.DeviceListEnvVar] != config.DeviceListAsVolumeMountsContainerPathRoot {
		t.Fatalf("volume-mounts must set the device-list env to its mount root: %+v", got.Envs)
	}
}

func TestAllocateCDIOnly(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyCDIAnnotations, config.DeviceListStrategyCDICRI})
	resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := resp.ContainerResponses[0]
	if _, ok := got.Envs["IX_VISIBLE_DEVICES"]; ok {
		t.Fatalf("pure CDI should not set IX_VISIBLE_DEVICES: %+v", got.Envs)
	}
	if got.Envs["IX_REPLICA_DEVICES"] != "GPU-aaa" {
		t.Fatalf("replica env: %+v", got.Envs)
	}
	if len(got.Devices) != 0 {
		t.Fatalf("pure CDI should not pass DeviceSpecs: %+v", got.Devices)
	}
	if len(got.CDIDevices) != 1 || got.CDIDevices[0].Name != "k8s.device-plugin.iluvatar.com/gpu=GPU-aaa" {
		t.Fatalf("CDIDevices: %+v", got.CDIDevices)
	}
	foundAnno := false
	for k, v := range got.Annotations {
		if strings.HasPrefix(k, "cdi.k8s.io/") && strings.Contains(v, "k8s.device-plugin.iluvatar.com/gpu=GPU-aaa") {
			foundAnno = true
		}
	}
	if !foundAnno {
		t.Fatalf("annotations: %+v", got.Annotations)
	}
}

func TestAllocateMixedAndReplicaDedup(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar, config.DeviceListStrategyCDICRI})
	resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{
			DevicesIDs: []string{"GPU-aaa", "GPU-aaa::1"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := resp.ContainerResponses[0]
	if got.Envs["IX_VISIBLE_DEVICES"] != "GPU-aaa" {
		t.Fatalf("env should be unique UUID, got %q", got.Envs["IX_VISIBLE_DEVICES"])
	}
	if got.Envs["IX_REPLICA_DEVICES"] != "GPU-aaa,GPU-aaa::1" {
		t.Fatalf("replica env: %q", got.Envs["IX_REPLICA_DEVICES"])
	}
	if len(got.CDIDevices) != 1 {
		t.Fatalf("expected one CDI device after UUID dedup, got %+v", got.CDIDevices)
	}
	if len(got.Devices) != 0 {
		t.Fatalf("mixed mode without passDeviceSpecs must not pass DeviceSpecs: %+v", got.Devices)
	}
}

func TestAllocatePassDeviceSpecs(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar})
	p.passDeviceSpecs = true
	resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := resp.ContainerResponses[0]
	if got.Envs["IX_VISIBLE_DEVICES"] != "GPU-aaa" {
		t.Fatalf("env: %+v", got.Envs)
	}
	if len(got.Devices) == 0 {
		t.Fatal("passDeviceSpecs=true should append DeviceSpecs")
	}

	p = testPlugin(t, []string{config.DeviceListStrategyCDIAnnotations, config.DeviceListStrategyCDICRI})
	p.passDeviceSpecs = true
	resp, err = p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got = resp.ContainerResponses[0]
	if len(got.Devices) != 0 {
		t.Fatalf("pure CDI returns before passDeviceSpecs, got %+v", got.Devices)
	}
}

func TestUniqueDeviceIDsIndex(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyCDICRI})
	p.deviceIDStrategy = config.DeviceIDStrategyIndex
	devices, err := p.resolveDevices([]string{"GPU-aaa", "GPU-aaa::1"})
	if err != nil {
		t.Fatal(err)
	}
	ids := p.getUniqueDeviceIDs(devices)
	if len(ids) != 1 || ids[0] != "0" {
		t.Fatalf("got %v", ids)
	}
}

func TestUniqueDeviceIDsAreSortedAndDeduplicated(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar})
	dev := p.devSet.Devices["GPU-aaa"]
	dev.Chips["GPU-ccc"] = &gpuallocator.Chip{UUID: "GPU-ccc", Index: 2, Minor: 2}
	dev.Chips["GPU-bbb"] = &gpuallocator.Chip{UUID: "GPU-bbb", Index: 1, Minor: 1}

	devices, err := p.resolveDevices([]string{"GPU-aaa", "GPU-aaa::1"})
	if err != nil {
		t.Fatal(err)
	}

	p.deviceIDStrategy = config.DeviceIDStrategyUUID
	if got := strings.Join(p.getUniqueDeviceIDs(devices), ","); got != "GPU-aaa,GPU-bbb,GPU-ccc" {
		t.Fatalf("uuid IDs: %q", got)
	}

	p.deviceIDStrategy = config.DeviceIDStrategyIndex
	if got := strings.Join(p.getUniqueDeviceIDs(devices), ","); got != "0,1,2" {
		t.Fatalf("index IDs: %q", got)
	}
}

func volcanoAnnotationPod(name, devices, predicate string) v1.Pod {
	return v1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name:      name,
		Namespace: "default",
		UID:       types.UID(name),
		Annotations: map[string]string{
			kube.ResourceNamePrefix + kube.PodDevVolcano: devices,
			kube.PodPredicateTime:                        predicate,
		},
	}}
}

func seedPodCache(t *testing.T, pods ...v1.Pod) {
	t.Helper()
	for i := range pods {
		pod := pods[i]
		kube.UpdatePodList(nil, &pod, kube.EventTypeAdd)
	}
	t.Cleanup(func() {
		for i := range pods {
			pod := pods[i]
			kube.UpdatePodList(nil, &pod, kube.EventTypeDelete)
		}
	})
}

func TestGetPreferredAllocationUsesDevVolcano(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar})
	p.kubeclient = &kube.KubeClient{}
	seedPodCache(t,
		volcanoAnnotationPod("newer", "GPU-a,GPU-b", "20"),
		volcanoAnnotationPod("older", "GPU-c,GPU-d", "10"),
	)

	available := []string{"GPU-a", "GPU-b", "GPU-c", "GPU-d"}
	resp, err := p.GetPreferredAllocation(context.Background(), &pluginapi.PreferredAllocationRequest{
		ContainerRequests: []*pluginapi.ContainerPreferredAllocationRequest{
			{AvailableDeviceIDs: available, AllocationSize: 2},
			{AvailableDeviceIDs: available, AllocationSize: 2},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.ContainerResponses) != 2 {
		t.Fatalf("responses: %+v", resp)
	}
	if strings.Join(resp.ContainerResponses[0].DeviceIDs, ",") != "GPU-c,GPU-d" {
		t.Fatalf("first container: %v", resp.ContainerResponses[0].DeviceIDs)
	}
	if strings.Join(resp.ContainerResponses[1].DeviceIDs, ",") != "GPU-a,GPU-b" {
		t.Fatalf("second container: %v", resp.ContainerResponses[1].DeviceIDs)
	}
}

func TestAllocateKeepsKubeletIDsWhenVolcanoAnnotationDiffers(t *testing.T) {
	p := testPlugin(t, []string{config.DeviceListStrategyEnvVar})
	p.kubeclient = &kube.KubeClient{}

	resp, err := p.Allocate(context.Background(), &pluginapi.AllocateRequest{
		ContainerRequests: []*pluginapi.ContainerAllocateRequest{{DevicesIDs: []string{"GPU-aaa"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.ContainerResponses[0].Envs[config.ReplicaDevicesEnvVar] != "GPU-aaa" {
		t.Fatalf("replica env: %+v", resp.ContainerResponses[0].Envs)
	}
}
