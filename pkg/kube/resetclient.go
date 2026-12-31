/*
Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
All Rights Reserved.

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
package kube

import (
	"context"
	"fmt"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"k8s.io/klog/v2"
	"sigs.k8s.io/yaml"
)

const (
	resetConfigDataKey = "gpuReset"
	resetPollInterval  = 200 * time.Millisecond
	resetWaitTimeout   = 60 * time.Second
)

// GPUResetInfo is the shared reset state stored in a per-node ConfigMap.
// Occupy is true while a component is still using the GPU.
type GPUResetInfo struct {
	NodeName string          `json:"nodename" yaml:"nodename"`
	Reset    bool            `json:"reset" yaml:"reset"`
	Occupy   map[string]bool `json:"occupy" yaml:"occupy"`
}

// ResetClient coordinates GPU reset with other node components.
type ResetClient struct {
	client    *KubeClient
	name      string
	namespace string
	mu        sync.Mutex
}

func NewResetClient() (*ResetClient, error) {
	client, err := NewKubeClient()
	if err != nil {
		return nil, err
	}
	return &ResetClient{
		client:    client,
		name:      ResetConfigName + client.NodeName,
		namespace: client.Namespace,
	}, nil
}

// Initialize registers the device plugin as occupied without wiping other
// participants' Occupy entries (e.g. ix-exporter).
func (c *ResetClient) Initialize(ctx context.Context) error {
	configMaps := c.client.Client.CoreV1().ConfigMaps(c.namespace)
	_, err := configMaps.Get(ctx, c.name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		info := GPUResetInfo{
			NodeName: c.client.NodeName,
			Reset:    false,
			Occupy: map[string]bool{
				DevicePluginName: true,
			},
		}
		data, marshalErr := yaml.Marshal(info)
		if marshalErr != nil {
			return fmt.Errorf("marshal initial GPU reset state: %w", marshalErr)
		}
		_, err = configMaps.Create(ctx, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: c.name, Namespace: c.namespace},
			Data:       map[string]string{resetConfigDataKey: string(data)},
		}, metav1.CreateOptions{})
		if err == nil {
			klog.Infof("Created GPU reset ConfigMap %s/%s", c.namespace, c.name)
			return nil
		}
		if !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("create reset ConfigMap %s/%s: %w", c.namespace, c.name, err)
		}
		// Concurrent create won; fall through and merge.
	} else if err != nil {
		return fmt.Errorf("get reset ConfigMap %s/%s: %w", c.namespace, c.name, err)
	}

	// Merge: clear in-progress reset flag and upsert our occupy key only.
	if err := c.updateState(ctx, func(info *GPUResetInfo) {
		info.Reset = false
		info.Occupy[DevicePluginName] = true
	}); err != nil {
		return fmt.Errorf("initialize reset ConfigMap %s/%s: %w", c.namespace, c.name, err)
	}
	klog.Infof("Initialized GPU reset ConfigMap %s/%s (merged occupy)", c.namespace, c.name)
	return nil
}

// Coordinate marks the reset request, waits for every participant to release
// the GPU, runs resetFn, then publishes completion and waits for recovery.
func (c *ResetClient) Coordinate(ctx context.Context, resetFn func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.updateState(ctx, func(info *GPUResetInfo) {
		info.Reset = true
		info.Occupy[DevicePluginName] = false
	}); err != nil {
		return fmt.Errorf("publish GPU reset request: %w", err)
	}

	if err := c.waitForOccupancy(ctx, false); err != nil {
		_ = c.publishIdle(context.Background())
		return fmt.Errorf("wait for reset participants to release GPU: %w", err)
	}

	resetErr := resetFn()
	publishErr := c.publishIdle(ctx)
	if publishErr != nil {
		if resetErr != nil {
			return fmt.Errorf("reset failed: %v; publish reset completion: %w", resetErr, publishErr)
		}
		return fmt.Errorf("publish GPU reset completion: %w", publishErr)
	}

	recoveryErr := c.waitForOccupancy(ctx, true)
	if resetErr != nil {
		if recoveryErr != nil {
			return fmt.Errorf("reset failed: %v; wait for participant recovery: %w", resetErr, recoveryErr)
		}
		return resetErr
	}
	if recoveryErr != nil {
		return fmt.Errorf("wait for reset participants to recover: %w", recoveryErr)
	}
	return nil
}

func (c *ResetClient) publishIdle(ctx context.Context) error {
	return c.updateState(ctx, func(info *GPUResetInfo) {
		info.Reset = false
		info.Occupy[DevicePluginName] = true
	})
}

func (c *ResetClient) updateState(ctx context.Context, mutate func(*GPUResetInfo)) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		configMaps := c.client.Client.CoreV1().ConfigMaps(c.namespace)
		cm, err := configMaps.Get(ctx, c.name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		info, err := decodeGPUResetInfo(cm, c.client.NodeName)
		if err != nil {
			return err
		}
		mutate(info)
		data, err := yaml.Marshal(info)
		if err != nil {
			return err
		}
		if cm.Data == nil {
			cm.Data = make(map[string]string)
		}
		cm.Data[resetConfigDataKey] = string(data)
		_, err = configMaps.Update(ctx, cm, metav1.UpdateOptions{})
		return err
	})
}

func (c *ResetClient) waitForOccupancy(ctx context.Context, expected bool) error {
	waitCtx, cancel := context.WithTimeout(ctx, resetWaitTimeout)
	defer cancel()
	ticker := time.NewTicker(resetPollInterval)
	defer ticker.Stop()

	for {
		cm, err := c.client.Client.CoreV1().ConfigMaps(c.namespace).
			Get(waitCtx, c.name, metav1.GetOptions{})
		if err == nil {
			info, decodeErr := decodeGPUResetInfo(cm, c.client.NodeName)
			if decodeErr != nil {
				return decodeErr
			}
			pending := make([]string, 0)
			for component, occupied := range info.Occupy {
				if occupied != expected {
					pending = append(pending, component)
				}
			}
			if len(pending) == 0 {
				return nil
			}
			klog.V(4).Infof("Waiting for GPU reset participants (expected occupy=%v): %v", expected, pending)
		} else if !apierrors.IsNotFound(err) {
			klog.Warningf("Failed to read GPU reset ConfigMap while waiting: %v", err)
		}

		select {
		case <-waitCtx.Done():
			return waitCtx.Err()
		case <-ticker.C:
		}
	}
}

func decodeGPUResetInfo(cm *corev1.ConfigMap, nodeName string) (*GPUResetInfo, error) {
	raw, ok := cm.Data[resetConfigDataKey]
	if !ok {
		return nil, fmt.Errorf("key %q is missing from ConfigMap %s/%s", resetConfigDataKey, cm.Namespace, cm.Name)
	}
	info := &GPUResetInfo{}
	if err := yaml.Unmarshal([]byte(raw), info); err != nil {
		return nil, fmt.Errorf("decode GPU reset state: %w", err)
	}
	if info.NodeName != "" && info.NodeName != nodeName {
		return nil, fmt.Errorf("reset ConfigMap node %q does not match local node %q", info.NodeName, nodeName)
	}
	info.NodeName = nodeName
	if info.Occupy == nil {
		info.Occupy = make(map[string]bool)
	}
	return info, nil
}
