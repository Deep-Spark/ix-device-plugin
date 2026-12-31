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

package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

// DeviceListStrategyFlag parses a single string or a list of strings.
type DeviceListStrategyFlag []string

// UnmarshalJSON accepts either a string or a list of strings.
func (f *DeviceListStrategyFlag) UnmarshalJSON(b []byte) error {
	var single string
	if err := json.Unmarshal(b, &single); err == nil {
		*f = []string{single}
		return nil
	}

	var multi []string
	if err := json.Unmarshal(b, &multi); err == nil {
		*f = multi
		return nil
	}

	return fmt.Errorf("invalid deviceListStrategy: %v", string(b))
}

// DeviceListStrategies records which strategies are enabled when passing
// the allocated device list to the container runtime.
type DeviceListStrategies map[string]bool

// NewDeviceListStrategies constructs a DeviceListStrategies set.
func NewDeviceListStrategies(strategies []string) (DeviceListStrategies, error) {
	ret := DeviceListStrategies{
		DeviceListStrategyEnvVar:         false,
		DeviceListStrategyVolumeMounts:   false,
		DeviceListStrategyCDIAnnotations: false,
		DeviceListStrategyCDICRI:         false,
	}
	for _, s := range strategies {
		if _, ok := ret[s]; !ok {
			return nil, fmt.Errorf("invalid strategy: %v", s)
		}
		ret[s] = true
	}
	return ret, nil
}

// Includes returns whether the given strategy is enabled.
func (s DeviceListStrategies) Includes(strategy string) bool {
	return s[strategy]
}

// AnyCDIEnabled returns whether any enabled strategy requires CDI.
func (s DeviceListStrategies) AnyCDIEnabled() bool {
	for k, v := range s {
		if strings.HasPrefix(k, "cdi-") && v {
			return true
		}
	}
	return false
}

// AllCDIEnabled returns whether every enabled strategy is a CDI strategy.
func (s DeviceListStrategies) AllCDIEnabled() bool {
	for k, v := range s {
		if !strings.HasPrefix(k, "cdi-") && v {
			return false
		}
	}
	return true
}
