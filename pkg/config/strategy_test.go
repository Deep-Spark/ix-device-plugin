package config

import (
	"strings"
	"testing"
)

func TestNewDeviceListStrategies(t *testing.T) {
	s, err := NewDeviceListStrategies([]string{DeviceListStrategyEnvVar})
	if err != nil {
		t.Fatal(err)
	}
	if !s.Includes(DeviceListStrategyEnvVar) {
		t.Fatal("expected envvar")
	}
	if s.AnyCDIEnabled() {
		t.Fatal("envvar-only should not enable CDI")
	}
	if s.AllCDIEnabled() {
		t.Fatal("envvar-only is not all-CDI")
	}

	s, err = NewDeviceListStrategies([]string{DeviceListStrategyCDIAnnotations, DeviceListStrategyCDICRI})
	if err != nil {
		t.Fatal(err)
	}
	if !s.AnyCDIEnabled() || !s.AllCDIEnabled() {
		t.Fatal("expected CDI-only strategies")
	}

	s, err = NewDeviceListStrategies([]string{DeviceListStrategyEnvVar, DeviceListStrategyCDICRI})
	if err != nil {
		t.Fatal(err)
	}
	if !s.AnyCDIEnabled() || s.AllCDIEnabled() {
		t.Fatal("mixed strategies should be any-CDI but not all-CDI")
	}

	if _, err := NewDeviceListStrategies([]string{"bogus"}); err == nil {
		t.Fatal("expected invalid strategy error")
	}
}

func TestDeviceListStrategyFlagUnmarshalJSON(t *testing.T) {
	var f DeviceListStrategyFlag
	if err := f.UnmarshalJSON([]byte(`"envvar"`)); err != nil {
		t.Fatal(err)
	}
	if len(f) != 1 || f[0] != DeviceListStrategyEnvVar {
		t.Fatalf("got %v", f)
	}

	if err := f.UnmarshalJSON([]byte(`["envvar","cdi-cri"]`)); err != nil {
		t.Fatal(err)
	}
	if len(f) != 2 {
		t.Fatalf("got %v", f)
	}

	if err := f.UnmarshalJSON([]byte(`{"bad":true}`)); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseConfigDeviceListStrategy(t *testing.T) {
	cfg, err := parseConfigFrom(strings.NewReader(`
resourceName: iluvatar.com/gpu
flags:
  plugin:
    deviceListStrategy: ["cdi-annotations", "cdi-cri"]
    deviceIDStrategy: uuid
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckConfig(); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Flags.Plugin.DeviceListStrategy) != 2 {
		t.Fatalf("got %v", cfg.Flags.Plugin.DeviceListStrategy)
	}

	cfg, err = parseConfigFrom(strings.NewReader(`
flags:
  plugin:
    deviceListStrategy: envvar
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckConfig(); err != nil {
		t.Fatal(err)
	}
	if cfg.Flags.Plugin.DeviceListStrategy[0] != DeviceListStrategyEnvVar {
		t.Fatalf("got %v", cfg.Flags.Plugin.DeviceListStrategy)
	}
}

func TestApplyDefaultsAndCheckConfig(t *testing.T) {
	cfg := &Config{}
	if err := cfg.CheckConfig(); err != nil {
		t.Fatal(err)
	}
	if cfg.Flags.Plugin.DeviceListStrategy[0] != DeviceListStrategyEnvVar {
		t.Fatalf("default strategy: %v", cfg.Flags.Plugin.DeviceListStrategy)
	}
	if cfg.Flags.Plugin.DeviceIDStrategy != DeviceIDStrategyUUID {
		t.Fatalf("default id strategy: %s", cfg.Flags.Plugin.DeviceIDStrategy)
	}
	if cfg.Flags.Plugin.PassDeviceSpecs {
		t.Fatal("passDeviceSpecs must default to false")
	}
	if cfg.Flags.IxDevRoot != DefaultIxDevRoot {
		t.Fatalf("default ixDevRoot: %s", cfg.Flags.IxDevRoot)
	}
	if cfg.Flags.IxDriverRoot != DefaultIxDriverRoot {
		t.Fatalf("default ixDriverRoot: %s", cfg.Flags.IxDriverRoot)
	}

	cfg, err := parseConfigFrom(strings.NewReader(`
flags:
  plugin:
    passDeviceSpecs: true
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckConfig(); err != nil {
		t.Fatal(err)
	}
	if !cfg.Flags.Plugin.PassDeviceSpecs {
		t.Fatal("expected passDeviceSpecs true from YAML")
	}

	cfg.Flags.Plugin.DeviceIDStrategy = "pci"
	if err := cfg.CheckConfig(); err == nil {
		t.Fatal("expected invalid deviceIDStrategy")
	}
}
