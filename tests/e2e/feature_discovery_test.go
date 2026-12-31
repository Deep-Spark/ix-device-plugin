package e2e

import (
	"context"
	"fmt"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestFeatureDiscoveryLabels(t *testing.T) {
	f := newFramework(t)
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()

	const (
		nodeTopologyGroupVersion = "topology.iluvatar.com/v1alpha1"
		nodeTopologiesResource   = "nodetopologies"
	)

	releaseName := fmt.Sprintf("%s-fd-%s", defaultHelmReleasePrefix, randomSuffix(5))
	if err := f.installChart(ctx, releaseName, []string{
		"devicePlugin.enabled=false",
		"ixfd.enabled=true",
		"nfd.enabled=true",
	}); err != nil {
		t.Fatalf("failed to install chart with feature-discovery enabled: %v", err)
	}
	t.Cleanup(func() { f.uninstallChart(context.Background(), releaseName) })

	if err := f.waitForDaemonSetReady(ctx, "app.kubernetes.io/name=ix-feature-discovery"); err != nil {
		t.Fatalf("ix-feature-discovery daemonset is not ready: %v", err)
	}
	dsList, err := f.clientSet.AppsV1().DaemonSets(f.testNamespace).List(ctx, metav1.ListOptions{
		LabelSelector: "app.kubernetes.io/name=ix-device-plugin",
	})
	if err != nil {
		t.Fatalf("failed to list device-plugin daemonsets: %v", err)
	}
	if len(dsList.Items) != 0 {
		t.Fatalf("expected no ix-device-plugin daemonset in standalone ixfd mode, got %d", len(dsList.Items))
	}

	nodes, err := f.nonControlPlaneNodes(ctx)
	if err != nil {
		t.Fatalf("failed to discover worker nodes: %v", err)
	}
	targetNode := nodes[0].Name

	if err := f.waitForClusterScopedCustomResource(ctx, nodeTopologyGroupVersion, nodeTopologiesResource, targetNode); err != nil {
		t.Fatalf(
			"nodetopologies resource %q for node %q was not found in %q: %v",
			nodeTopologiesResource,
			targetNode,
			nodeTopologyGroupVersion,
			err,
		)
	}

	if err := f.waitForNodeFeature(ctx, targetNode); err != nil {
		t.Fatalf("nodefeature object for node %q was not created: %v", targetNode, err)
	}

	expected := expectedLabelPatterns(f.nodeLabelPrefix, f.driverEnabled)
	if err := f.waitForNodeLabels(ctx, targetNode, expected); err != nil {
		t.Fatalf("expected labels were not found on node %q: %v", targetNode, err)
	}
}

func TestDevicePluginAndFeatureDiscoveryInstallSuccess(t *testing.T) {
	f := newFramework(t)
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()

	releaseName := fmt.Sprintf("%s-combo-%s", defaultHelmReleasePrefix, randomSuffix(5))
	if err := f.installChart(ctx, releaseName, []string{
		"devicePlugin.enabled=true",
		"ixfd.enabled=true",
		"nfd.enabled=true",
	}); err != nil {
		t.Fatalf("failed to install chart with both device-plugin and ixfd enabled: %v", err)
	}
	t.Cleanup(func() { f.uninstallChart(context.Background(), releaseName) })

	if err := f.waitForDaemonSetReady(ctx, "app.kubernetes.io/name=ix-device-plugin"); err != nil {
		t.Fatalf("ix-device-plugin daemonset is not ready: %v", err)
	}
	if err := f.waitForDaemonSetReady(ctx, "app.kubernetes.io/name=ix-feature-discovery"); err != nil {
		t.Fatalf("ix-feature-discovery daemonset is not ready: %v", err)
	}
}

func expectedLabelPatterns(prefix string, driverEnabled bool) map[string]string {
	if !driverEnabled {
		return map[string]string{
			prefix + "/ix.timestamp": "^[0-9]{10}$",
		}
	}

	return map[string]string{
		prefix + "/ix.timestamp":               "^[0-9]{10}$",
		prefix + "/ix.driver-version.major":    "^[0-9]+$",
		prefix + "/ix.driver-version.minor":    "^[0-9]+$",
		prefix + "/ix.driver-version.revision": "^[0-9]*$",
		prefix + "/cuda.runtime-version.major": "^[0-9]+$",
		prefix + "/cuda.runtime-version.minor": "^[0-9]+$",
		prefix + "/cuda.runtime-version.full":  "^[0-9]+\\.[0-9]+$",
		prefix + "/gpu.machine":                "^.+$",
		prefix + "/gpu.product":                "^.+$",
		prefix + "/gpu.count":                  "^[0-9]+$",
		prefix + "/gpu.memory":                 "^[0-9]+$",
	}
}
