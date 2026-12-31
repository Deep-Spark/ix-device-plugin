package fdlabel

import (
	"fmt"
	"testing"

	"gitee.com/deep-spark/ix-device-plugin/pkg/fdresource"
)

type fakeDevice struct {
	name    string
	nameErr error
	memory  uint64
	memErr  error
}

func (d fakeDevice) GetName() (string, error) {
	return d.name, d.nameErr
}

func (d fakeDevice) GetTotalMemoryMB() (uint64, error) {
	return d.memory, d.memErr
}

type fakeManager struct {
	devices []fdresource.Device
	err     error
}

func (m fakeManager) Init() error     { return nil }
func (m fakeManager) Shutdown() error { return nil }
func (m fakeManager) GetDevices() ([]fdresource.Device, error) {
	return m.devices, m.err
}
func (m fakeManager) GetIXDriverVersion() (string, error) { return "4.2.0", nil }
func (m fakeManager) GetCudaRuntimeVersion() (*uint, *uint, error) {
	major, minor := uint(11), uint(8)
	return &major, &minor, nil
}

func TestNewIXResourceLabelerSkipsFailedIdentityQueries(t *testing.T) {
	devices := make([]fdresource.Device, 0, 16)
	for i := 0; i < 12; i++ {
		devices = append(devices, fakeDevice{name: "BI-V150S", memory: 32768})
	}
	for i := 12; i < 16; i++ {
		devices = append(devices, fakeDevice{nameErr: fmt.Errorf("Failed to get device name of gpu")})
	}

	labeler, err := newIXResourceLabeler(fakeManager{devices: devices})
	if err != nil {
		t.Fatalf("newIXResourceLabeler returned error: %v", err)
	}
	labels, err := labeler.Labels()
	if err != nil {
		t.Fatalf("Labels returned error: %v", err)
	}

	if got := labels[nodeLabelPrefix+"/gpu.present"]; got != "true" {
		t.Errorf("gpu.present=%q, want true", got)
	}
	if got := labels[nodeLabelPrefix+"/gpu.product"]; got != "BI-V150S" {
		t.Errorf("gpu.product=%q, want BI-V150S", got)
	}
	if got := labels[nodeLabelPrefix+"/gpu.count"]; got != "12" {
		t.Errorf("gpu.count=%q, want 12", got)
	}
	if got := labels[nodeLabelPrefix+"/gpu.memory"]; got != "32768" {
		t.Errorf("gpu.memory=%q, want 32768", got)
	}
}

func TestNewIXResourceLabelerAllIdentityQueriesFailed(t *testing.T) {
	devices := []fdresource.Device{
		fakeDevice{nameErr: fmt.Errorf("Failed to get device name of gpu")},
		fakeDevice{name: "BI-V150S", memErr: fmt.Errorf("Failed to get memory information of gpu")},
	}

	labeler, err := newIXResourceLabeler(fakeManager{devices: devices})
	if err != nil {
		t.Fatalf("newIXResourceLabeler returned error: %v", err)
	}
	labels, err := labeler.Labels()
	if err != nil {
		t.Fatalf("Labels returned error: %v", err)
	}

	if got := labels[nodeLabelPrefix+"/gpu.present"]; got != "false" {
		t.Errorf("gpu.present=%q, want false", got)
	}
	if _, ok := labels[nodeLabelPrefix+"/gpu.count"]; ok {
		t.Errorf("gpu.count should be absent when no usable GPUs remain")
	}
}
