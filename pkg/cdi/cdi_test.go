package cdi

import (
	"testing"

	"gitee.com/deep-spark/ix-device-plugin/pkg/config"
)

func TestNewNullWhenCDIDisabled(t *testing.T) {
	cfg := &config.Config{}
	cfg.ApplyDefaults()
	strategies, err := config.NewDeviceListStrategies(cfg.Flags.Plugin.DeviceListStrategy)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(cfg, strategies)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := h.(*null); !ok {
		t.Fatalf("expected null handler, got %T", h)
	}
	if err := h.CreateSpecFile(); err != nil {
		t.Fatal(err)
	}
	if got := h.QualifiedName("gpu", "GPU-1"); got != "" {
		t.Fatalf("null QualifiedName: %q", got)
	}
}

func TestQualifiedName(t *testing.T) {
	cfg := &config.Config{}
	cfg.Flags.Plugin.DeviceListStrategy = config.DeviceListStrategyFlag{config.DeviceListStrategyCDICRI}
	cfg.ApplyDefaults()
	strategies, err := config.NewDeviceListStrategies(cfg.Flags.Plugin.DeviceListStrategy)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(cfg, strategies)
	if err != nil {
		t.Fatal(err)
	}
	got := h.QualifiedName("gpu", "GPU-abc")
	want := "k8s.device-plugin.iluvatar.com/gpu=GPU-abc"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if len(h.AdditionalDevices()) != 0 {
		t.Fatalf("additional devices should be empty")
	}
}

