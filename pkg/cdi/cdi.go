/*
Copyright (c) 2026, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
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

package cdi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gitee.com/deep-spark/ix-container-runtime/pkg/ixcdi"
	transformroot "gitee.com/deep-spark/ix-container-runtime/pkg/ixcdi/transform/root"
	"gitee.com/deep-spark/ix-device-plugin/pkg/config"
	"k8s.io/klog/v2"
	cdiapi "tags.cncf.io/container-device-interface/pkg/cdi"
	cdiparser "tags.cncf.io/container-device-interface/pkg/parser"
)

const cdiRoot = "/var/run/cdi"

type cdiHandler struct {
	vendor           string
	deviceIDStrategy string
	driverRoot       string
	devRoot          string
	targetDriverRoot string
	targetDevRoot    string
	ixCDIHookPath    string

	cdilib ixcdi.Interface
}

var _ Interface = &cdiHandler{}

// New constructs a CDI handler. When no CDI strategy is enabled, a null handler is returned.
func New(cfg *config.Config, strategies config.DeviceListStrategies) (Interface, error) {
	if !strategies.AnyCDIEnabled() {
		return NewNullHandler(), nil
	}

	deviceIDStrategy := cfg.Flags.Plugin.DeviceIDStrategy
	if deviceIDStrategy == "" {
		deviceIDStrategy = config.DeviceIDStrategyUUID
	}
	namer, err := ixcdi.NewDeviceNamer(deviceIDStrategy)
	if err != nil {
		return nil, err
	}

	driverRoot := cfg.Flags.Plugin.ContainerDriverRoot
	if driverRoot == "" {
		driverRoot = config.DefaultContainerDriverRoot
	}
	devRoot := "/"
	targetDriverRoot := cfg.Flags.IxDriverRoot
	if targetDriverRoot == "" {
		targetDriverRoot = config.DefaultIxDriverRoot
	}
	targetDevRoot := cfg.Flags.IxDevRoot
	if targetDevRoot == "" {
		targetDevRoot = config.DefaultIxDevRoot
	}
	hookPath := cfg.Flags.Plugin.IxCDIHookPath
	if hookPath == "" {
		hookPath = config.DefaultIxCDIHookPath
	}

	cdilib, err := ixcdi.New(
		ixcdi.WithMode(ixcdi.ModeIxml),
		ixcdi.WithVendor(config.DefaultCDIVendor),
		ixcdi.WithClass(config.DefaultCDIClass),
		ixcdi.WithDeviceNamers(namer),
		ixcdi.WithDriverRoot(driverRoot),
		ixcdi.WithDevRoot(devRoot),
		ixcdi.WithIxCDIHookPath(hookPath),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create ixcdi library: %v", err)
	}

	return &cdiHandler{
		vendor:           config.DefaultCDIVendor,
		deviceIDStrategy: deviceIDStrategy,
		driverRoot:       driverRoot,
		devRoot:          devRoot,
		targetDriverRoot: targetDriverRoot,
		targetDevRoot:    targetDevRoot,
		ixCDIHookPath:    hookPath,
		cdilib:           cdilib,
	}, nil
}

// CreateSpecFile generates a CDI spec for GPUs and writes it under /var/run/cdi.
func (c *cdiHandler) CreateSpecFile() error {
	klog.Infof("Generating CDI spec for resource: %s/%s", c.vendor, config.DefaultCDIClass)

	spec, err := c.cdilib.GetSpec()
	if err != nil {
		return fmt.Errorf("failed to get CDI spec: %v", err)
	}

	transformer := transformroot.NewDriverTransformer(
		transformroot.WithDriverRoot(c.driverRoot),
		transformroot.WithTargetDriverRoot(c.targetDriverRoot),
		transformroot.WithDevRoot(c.devRoot),
		transformroot.WithTargetDevRoot(c.targetDevRoot),
	)
	if err := transformer.Transform(spec.Raw()); err != nil {
		return fmt.Errorf("failed to transform driver root in CDI spec: %v", err)
	}

	specName, err := cdiapi.GenerateNameForSpec(spec.Raw())
	if err != nil {
		return fmt.Errorf("failed to generate spec name: %v", err)
	}

	if err := os.MkdirAll(cdiRoot, 0o755); err != nil {
		return fmt.Errorf("failed to create CDI root %s: %v", cdiRoot, err)
	}

	path := filepath.Join(cdiRoot, specName+".yaml")
	if err := spec.Save(path); err != nil {
		if strings.Contains(err.Error(), "invalid device, empty device edits") {
			klog.ErrorS(err, "Ignoring empty CDI specs", "vendor", c.vendor, "class", config.DefaultCDIClass)
			return nil
		}
		return fmt.Errorf("failed to save CDI spec: %v", err)
	}
	klog.Infof("Wrote CDI spec %s", path)
	return nil
}

// QualifiedName constructs a CDI qualified device name.
func (c *cdiHandler) QualifiedName(class string, id string) string {
	return cdiparser.QualifiedName(c.vendor, class, id)
}

// AdditionalDevices is reserved for extra CDI classes (GDS/MOFED/IMEX). Empty this round.
func (c *cdiHandler) AdditionalDevices() []string {
	return nil
}
