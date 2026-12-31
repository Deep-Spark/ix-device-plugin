/*
Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
Copyright (c) NVIDIA CORPORATION. All Rights Reserved.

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

package config

import (
	"fmt"
	"io"
	"os"

	"github.com/urfave/cli/v2"
	"sigs.k8s.io/yaml"
)

type Flags struct {
	SplitBoard   bool        `json:"splitboard"                yaml:"splitboard"`
	UseVolcano   bool        `json:"usevolcano"                yaml:"usevolcano"`
	ResetGpu     bool        `json:"reset_gpu"                 yaml:"reset_gpu"`
	LogToFile    bool        `json:"log_to_file"               yaml:"log_to_file"`
	IxDriverRoot string      `json:"ixDriverRoot,omitempty"    yaml:"ixDriverRoot,omitempty"`
	IxDevRoot    string      `json:"ixDevRoot,omitempty"       yaml:"ixDevRoot,omitempty"`
	Plugin       PluginFlags `json:"plugin,omitempty"          yaml:"plugin,omitempty"`
}

// PluginFlags holds CDI and device-list injection settings.
type PluginFlags struct {
	PassDeviceSpecs     bool                   `json:"passDeviceSpecs,omitempty"     yaml:"passDeviceSpecs,omitempty"`
	DeviceListStrategy  DeviceListStrategyFlag `json:"deviceListStrategy,omitempty"  yaml:"deviceListStrategy,omitempty"`
	DeviceIDStrategy    string                 `json:"deviceIDStrategy,omitempty"    yaml:"deviceIDStrategy,omitempty"`
	CDIAnnotationPrefix string                 `json:"cdiAnnotationPrefix,omitempty" yaml:"cdiAnnotationPrefix,omitempty"`
	IxCDIHookPath       string                 `json:"ixCDIHookPath,omitempty"       yaml:"ixCDIHookPath,omitempty"`
	ContainerDriverRoot string                 `json:"containerDriverRoot,omitempty" yaml:"containerDriverRoot,omitempty"`
}

type ReplicatedResources struct {
	Replicas int `json:"replicas"         yaml:"replicas"`
}

// Sharing encapsulates the set of sharing strategies that are supported.
type Sharing struct {
	// TimeSlicing defines the set of replicas to be made for timeSlicing available resources.
	TimeSlicing ReplicatedResources `json:"timeSlicing,omitempty" yaml:"timeSlicing,omitempty"`
	// MPS defines the set of replicas to be shared using MPS
	MPS *ReplicatedResources `json:"mps,omitempty"         yaml:"mps,omitempty"`
}

// Config is a versioned struct used to hold configuration information.
type Config struct {
	ResourceName string  `json:"resourceName"         yaml:"resourceName"`
	Flags        Flags   `json:"flags,omitempty"     yaml:"flags,omitempty"`
	Sharing      Sharing `json:"sharing,omitempty"   yaml:"sharing,omitempty"`
}

func parseConfigFrom(reader io.Reader) (*Config, error) {
	var err error
	var configYaml []byte

	configYaml, err = io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read error: %v", err)
	}

	var cfg Config
	err = yaml.Unmarshal(configYaml, &cfg)
	if err != nil {
		return nil, fmt.Errorf("unmarshal error: %v", err)
	}

	return &cfg, nil
}

func (f *Flags) UpdateFromCLIFlags(c *cli.Context, flags []cli.Flag) {
	for _, flag := range flags {
		for _, n := range flag.Names() {
			if !c.IsSet(n) {
				continue
			}
			switch n {
			case "splitboard":
				f.SplitBoard = c.Bool(n)
			case "usevolcano":
				f.UseVolcano = c.Bool(n)
			case "reset_gpu":
				f.ResetGpu = c.Bool(n)
			case "log_to_file":
				f.LogToFile = c.Bool(n)
			case "ix-driver-root":
				f.IxDriverRoot = c.String(n)
			case "ix-dev-root":
				f.IxDevRoot = c.String(n)
			case "device-list-strategy":
				f.Plugin.DeviceListStrategy = DeviceListStrategyFlag(c.StringSlice(n))
			case "device-id-strategy":
				f.Plugin.DeviceIDStrategy = c.String(n)
			case "cdi-annotation-prefix":
				f.Plugin.CDIAnnotationPrefix = c.String(n)
			case "ix-cdi-hook-path":
				f.Plugin.IxCDIHookPath = c.String(n)
			case "container-driver-root":
				f.Plugin.ContainerDriverRoot = c.String(n)
			case "pass-device-specs":
				f.Plugin.PassDeviceSpecs = c.Bool(n)
			default:
				panic(fmt.Errorf("unsupported flag type for %v", n))
			}
		}
	}
}

func (c *Config) ApplyDefaults() {
	if len(c.Flags.Plugin.DeviceListStrategy) == 0 {
		c.Flags.Plugin.DeviceListStrategy = DeviceListStrategyFlag{DeviceListStrategyEnvVar}
	}
	if c.Flags.Plugin.DeviceIDStrategy == "" {
		c.Flags.Plugin.DeviceIDStrategy = DeviceIDStrategyUUID
	}
	if c.Flags.Plugin.CDIAnnotationPrefix == "" {
		c.Flags.Plugin.CDIAnnotationPrefix = DefaultCDIAnnotationPrefix
	}
	if c.Flags.Plugin.IxCDIHookPath == "" {
		c.Flags.Plugin.IxCDIHookPath = DefaultIxCDIHookPath
	}
	if c.Flags.Plugin.ContainerDriverRoot == "" {
		c.Flags.Plugin.ContainerDriverRoot = DefaultContainerDriverRoot
	}
	if c.Flags.IxDriverRoot == "" {
		c.Flags.IxDriverRoot = DefaultIxDriverRoot
	}
	if c.Flags.IxDevRoot == "" {
		c.Flags.IxDevRoot = DefaultIxDevRoot
	}
}

func (c *Config) CheckConfig() error {
	c.ApplyDefaults()

	// Replicas default value is 0, meaning no sharing.
	if c.Sharing.TimeSlicing.Replicas < 0 {
		return fmt.Errorf("timeSlicing.replicas must be > 0, got %d.", c.Sharing.TimeSlicing.Replicas)
	}
	if c.Flags.ResetGpu && c.Sharing.TimeSlicing.Replicas > 0 {
		return fmt.Errorf("reset_gpu and timeSlicing.replicas cannot be used together.")
	}
	switch c.Flags.Plugin.DeviceIDStrategy {
	case DeviceIDStrategyUUID, DeviceIDStrategyIndex:
	default:
		return fmt.Errorf("invalid deviceIDStrategy %q, must be %q or %q", c.Flags.Plugin.DeviceIDStrategy, DeviceIDStrategyUUID, DeviceIDStrategyIndex)
	}
	if _, err := NewDeviceListStrategies(c.Flags.Plugin.DeviceListStrategy); err != nil {
		return err
	}
	return nil
}

func LoadConfig(c *cli.Context, flags []cli.Flag) (*Config, error) {
	reader, err := os.Open(ConfigDirectory)
	if err != nil {
		return nil, fmt.Errorf("error opening config file: %v", err)
	}

	defer reader.Close()

	config, err := parseConfigFrom(reader)
	if err != nil {
		return nil, fmt.Errorf("error parsing config file: %v", err)
	}

	config.Flags.UpdateFromCLIFlags(c, flags)
	config.ApplyDefaults()

	return config, nil
}
