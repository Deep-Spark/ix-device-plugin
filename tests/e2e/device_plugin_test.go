package e2e

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDevicePluginDeploymentAndBasicAvailability(t *testing.T) {
	f := newFramework(t)
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()

	releaseName := fmt.Sprintf("%s-device-%s", defaultHelmReleasePrefix, randomSuffix(5))
	if err := f.installChart(ctx, releaseName, []string{
		"ixfd.enabled=false",
	}); err != nil {
		t.Fatalf("failed to install chart: %v", err)
	}
	t.Cleanup(func() { f.uninstallChart(context.Background(), releaseName) })

	if err := f.waitForDaemonSetReady(ctx, "app.kubernetes.io/name=ix-device-plugin"); err != nil {
		t.Fatalf("device-plugin daemonset is not ready: %v", err)
	}

	nodes, err := f.nonControlPlaneNodes(ctx)
	if err != nil {
		t.Fatalf("failed to discover worker nodes: %v", err)
	}
	targetNode := nodes[0].Name

	if err := f.waitForNodeResourceCapacity(ctx, targetNode, f.resourceName); err != nil {
		t.Fatalf("resource %q was not exposed on node %q: %v", f.resourceName, targetNode, err)
	}

	jobPath := envOrDefault("E2E_GPU_JOB_FILE", defaultGPUJobPath(t))
	jobNames, err := createOrUpdateJobsFromFile(ctx, f.clientSet, f.testNamespace, jobPath)
	if err != nil {
		t.Fatalf("failed to create gpu job from %q: %v", jobPath, err)
	}
	if len(jobNames) == 0 {
		t.Fatalf("no jobs created from %q", jobPath)
	}

	t.Cleanup(func() {
		for _, jobName := range jobNames {
			_ = f.clientSet.BatchV1().Jobs(f.testNamespace).Delete(context.Background(), jobName, metav1.DeleteOptions{})
		}
	})

	if err := waitForJobSuccess(ctx, f.clientSet, f.testNamespace, jobNames[0], f.timeout); err != nil {
		t.Fatalf("gpu job %q did not complete successfully: %v", jobNames[0], err)
	}
}

func defaultGPUJobPath(t *testing.T) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("failed to determine e2e package path")
	}
	projectRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return filepath.Join(projectRoot, "testdata", "job-1.yaml")
}
