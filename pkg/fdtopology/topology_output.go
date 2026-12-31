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
package fdtopology

import (
	"context"
	"fmt"

	topologyv1alpha1 "gitee.com/deep-spark/ix-device-plugin/pkg/api/v1alpha1"
	"gitee.com/deep-spark/ix-device-plugin/pkg/fdconfig"

	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
)

// Outputer defines a mechanism to output node topology CRs.
type Outputer interface {
	Output() error
}

// NodeTopologyOutputer creates or updates node-level NodeTopology resources.
type NodeTopologyOutputer struct {
	nodeConfig fdconfig.NodeConfig
	kubeClient ctrlclient.Client
}

// NewOutputer creates a NodeTopologyOutputer.
func NewOutputer(nodeConfig fdconfig.NodeConfig, kubeClientConfig fdconfig.KubeClientConfig) (Outputer, error) {
	if nodeConfig.Name == "" {
		return nil, fmt.Errorf("required flag node-name not set")
	}

	restConfig, err := kubeClientConfig.NewClientSetConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to build kubernetes rest config: %w", err)
	}

	scheme := runtime.NewScheme()
	if err := topologyv1alpha1.AddToScheme(scheme); err != nil {
		return nil, fmt.Errorf("failed to register topology API scheme: %w", err)
	}

	kubeClient, err := ctrlclient.New(restConfig, ctrlclient.Options{Scheme: scheme})
	if err != nil {
		return nil, fmt.Errorf("failed to create topology kubernetes client: %w", err)
	}

	return &NodeTopologyOutputer{
		nodeConfig: nodeConfig,
		kubeClient: kubeClient,
	}, nil
}

// Output creates or updates the node-specific NodeTopology custom resource.
func (n *NodeTopologyOutputer) Output() error {
	spec, err := discoverNodeTopologySpec(n.nodeConfig.Name)
	if err != nil {
		return fmt.Errorf("failed to discover node topology spec: %w", err)
	}
	klog.Infof("Get node %s topology spec: %v\n", n.nodeConfig.Name, spec)

	ctx := context.TODO()
	resourceName := n.nodeConfig.Name
	current := &topologyv1alpha1.NodeTopology{}
	key := types.NamespacedName{Name: resourceName}

	if err := n.kubeClient.Get(ctx, key, current); apierrors.IsNotFound(err) {
		klog.Infof("Creating NodeTopology object %s", resourceName)
		resource := &topologyv1alpha1.NodeTopology{
			TypeMeta: metav1.TypeMeta{
				APIVersion: topologyv1alpha1.GroupVersion.String(),
				Kind:       "NodeTopology",
			},
			ObjectMeta: metav1.ObjectMeta{Name: resourceName},
			Spec:       spec,
		}
		if err := n.kubeClient.Create(ctx, resource); err != nil {
			if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
				klog.Warningf("NodeTopology CRD is not available, skip reporting for node %s: %v", resourceName, err)
				return nil
			}
			return fmt.Errorf("failed to create NodeTopology object %q: %w", resourceName, err)
		}
		klog.Infof("NodeTopology object %s created successfully", resourceName)
		return nil
	} else if err != nil {
		if meta.IsNoMatchError(err) {
			klog.Warningf("NodeTopology CRD is not available, skip reporting for node %s: %v", resourceName, err)
			return nil
		}
		return fmt.Errorf("failed to get NodeTopology object %s: %w", resourceName, err)
	}

	updated := current.DeepCopy()
	updated.Spec = spec
	if equality.Semantic.DeepEqual(current.Spec, updated.Spec) {
		klog.Infof("No changes detected in NodeTopology object %s, skipping update", resourceName)
		return nil
	}

	klog.Infof("Updating NodeTopology object %s", resourceName)
	if err := n.kubeClient.Update(ctx, updated); err != nil {
		return fmt.Errorf("failed to update NodeTopology object %q: %w", resourceName, err)
	}
	klog.Infof("NodeTopology object %s updated successfully", resourceName)
	return nil
}
