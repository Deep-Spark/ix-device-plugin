package e2e

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	nfdclientset "sigs.k8s.io/node-feature-discovery/pkg/generated/clientset/versioned"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	apiruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	clientset "k8s.io/client-go/kubernetes"
	k8sscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	defaultResourceName      = "iluvatar.com/gpu"
	defaultNodeLabelPrefix   = "iluvatar.com"
	defaultPollInterval      = 2 * time.Second
	defaultTestTimeout       = 5 * time.Minute
	defaultNamespacePrefix   = "ix-device-plugin-e2e"
	defaultHelmReleasePrefix = "ix-device-plugin-e2e"
)

func init() {
	rand.Seed(time.Now().UnixNano())
}

type framework struct {
	t *testing.T

	kubeconfig string
	helmChart  string
	timeout    time.Duration

	imageRepository string
	imageTag        string
	imagePullPolicy string

	resourceName    string
	nodeLabelPrefix string
	driverEnabled   bool

	testNamespace string

	clientConfig *rest.Config
	clientSet    clientset.Interface
	dynamicSet   dynamic.Interface
	nfdClient    *nfdclientset.Clientset
}

func newFramework(t *testing.T) *framework {
	t.Helper()

	if !mustRunE2E() {
		t.Skip("set E2E_RUN=true to execute e2e tests")
	}

	kubeconfig := envOrDefault("KUBECONFIG", clientcmd.RecommendedHomeFile)
	helmChart := envOrDefault("HELM_CHART", defaultHelmChartPath(t))
	timeout := parseDurationSecondsOrDefault("E2E_TIMEOUT_SECONDS", defaultTestTimeout)
	imageRepository := firstNonEmptyEnv("E2E_IMAGE_REPOSITORY", "E2E_IMAGE_REPO")
	imageTag := firstNonEmptyEnv("E2E_IMAGE_TAG")
	imagePullPolicy := firstNonEmptyEnv("E2E_IMAGE_PULL_POLICY")
	resourceName := envOrDefault("E2E_RESOURCE_NAME", defaultResourceName)
	nodeLabelPrefix := envOrDefault("E2E_NODE_LABEL_PREFIX", defaultNodeLabelPrefix)
	driverEnabled := parseBoolOrDefault("IX_DRIVER_ENABLED", true)

	cfg, err := buildConfigFromKubeconfig(kubeconfig)
	if err != nil {
		if os.IsNotExist(err) {
			cfg, err = rest.InClusterConfig()
			if err != nil {
				t.Fatalf("failed to build kubeconfig %q and in-cluster config: %v", kubeconfig, err)
			}
			kubeconfig = ""
		} else {
			t.Fatalf("failed to build kubeconfig %q: %v", kubeconfig, err)
		}
	}

	cs, err := clientset.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("failed to create kubernetes clientset: %v", err)
	}

	dynamicSet, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("failed to create kubernetes dynamic client: %v", err)
	}

	nfdClient, err := nfdclientset.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("failed to create nfd clientset: %v", err)
	}

	f := &framework{
		t:               t,
		kubeconfig:      kubeconfig,
		helmChart:       helmChart,
		timeout:         timeout,
		imageRepository: imageRepository,
		imageTag:        imageTag,
		imagePullPolicy: imagePullPolicy,
		resourceName:    resourceName,
		nodeLabelPrefix: nodeLabelPrefix,
		driverEnabled:   driverEnabled,
		clientConfig:    cfg,
		clientSet:       cs,
		dynamicSet:      dynamicSet,
		nfdClient:       nfdClient,
	}

	f.testNamespace = f.createTestNamespace()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), defaultTestTimeout)
		defer cancel()
		f.cleanupNodeLabels(ctx)
		f.cleanupNodeFeatures(ctx)
		f.deleteTestNamespace(ctx)
	})

	return f
}

func (f *framework) createTestNamespace() string {
	f.t.Helper()

	base := envOrDefault("E2E_NAMESPACE_PREFIX", defaultNamespacePrefix)
	name := fmt.Sprintf("%s-%s", base, randomSuffix(6))

	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"app.kubernetes.io/part-of": "ix-device-plugin-e2e",
			},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := f.clientSet.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{}); err != nil {
		f.t.Fatalf("failed to create test namespace %q: %v", name, err)
	}

	return name
}

func (f *framework) deleteTestNamespace(ctx context.Context) {
	f.t.Helper()

	err := f.clientSet.CoreV1().Namespaces().Delete(ctx, f.testNamespace, metav1.DeleteOptions{})
	if err != nil && !k8serrors.IsNotFound(err) {
		f.t.Logf("failed to delete namespace %q: %v", f.testNamespace, err)
		return
	}

	_ = wait.PollUntilContextTimeout(ctx, defaultPollInterval, 2*time.Minute, true, func(ctx context.Context) (bool, error) {
		_, err := f.clientSet.CoreV1().Namespaces().Get(ctx, f.testNamespace, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			return true, nil
		}
		return false, nil
	})
}

func (f *framework) installChart(ctx context.Context, releaseName string, values []string) error {
	args := []string{
		"upgrade",
		"--install",
		releaseName,
		f.helmChart,
		"--namespace",
		f.testNamespace,
		"--create-namespace",
		"--wait",
		"--atomic",
		"--timeout",
		f.timeout.String(),
	}

	// Optional image overrides for CI jobs that validate unpublished images.
	// Support both E2E_IMAGE_REPOSITORY and legacy E2E_IMAGE_REPO.
	if f.imageRepository != "" {
		values = append(values, fmt.Sprintf("image.repository=%s", f.imageRepository))
	}
	if f.imageTag != "" {
		values = append(values, fmt.Sprintf("image.tag=%s", f.imageTag))
	}
	if f.imagePullPolicy != "" {
		values = append(values, fmt.Sprintf("image.pullPolicy=%s", f.imagePullPolicy))
	}

	for _, value := range values {
		args = append(args, "--set", value)
	}

	out, err := f.runCommand(ctx, "helm", args...)
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cleanupOut, cleanupErr := f.runCommand(
			cleanupCtx,
			"helm",
			"uninstall",
			releaseName,
			"--namespace",
			f.testNamespace,
			"--wait",
			"--timeout",
			"2m",
		)
		if cleanupErr != nil && !strings.Contains(cleanupOut, "not found") {
			return fmt.Errorf(
				"helm install/upgrade failed: %w\n%s\ncleanup failed: %v\n%s",
				err, out, cleanupErr, cleanupOut,
			)
		}
		return fmt.Errorf("helm install/upgrade failed: %w\n%s\ncleanup output:\n%s", err, out, cleanupOut)
	}
	return nil
}

func (f *framework) uninstallChart(ctx context.Context, releaseName string) {
	f.t.Helper()

	out, err := f.runCommand(ctx, "helm", "uninstall", releaseName, "--namespace", f.testNamespace)
	if err != nil && !strings.Contains(out, "not found") {
		f.t.Logf("failed to uninstall release %q: %v\n%s", releaseName, err, out)
	}
}

func (f *framework) runCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = os.Environ()
	if f.kubeconfig != "" {
		cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECONFIG=%s", f.kubeconfig))
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func (f *framework) waitForDaemonSetReady(ctx context.Context, labelSelector string) error {
	return wait.PollUntilContextTimeout(ctx, defaultPollInterval, f.timeout, true, func(ctx context.Context) (bool, error) {
		dsList, err := f.clientSet.AppsV1().DaemonSets(f.testNamespace).List(ctx, metav1.ListOptions{
			LabelSelector: labelSelector,
		})
		if err != nil {
			return false, err
		}
		if len(dsList.Items) == 0 {
			return false, nil
		}

		for _, ds := range dsList.Items {
			if ds.Status.DesiredNumberScheduled == 0 {
				return false, nil
			}
			if ds.Status.NumberReady != ds.Status.DesiredNumberScheduled {
				return false, nil
			}
			if ds.Status.UpdatedNumberScheduled != ds.Status.DesiredNumberScheduled {
				return false, nil
			}
		}
		return true, nil
	})
}

func (f *framework) nonControlPlaneNodes(ctx context.Context) ([]corev1.Node, error) {
	nodeList, err := f.clientSet.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	if len(nodeList.Items) == 0 {
		return nil, fmt.Errorf("no nodes found in cluster")
	}

	out := make([]corev1.Node, 0, len(nodeList.Items))
	for _, node := range nodeList.Items {
		if hasControlPlaneTaint(node.Spec.Taints) {
			continue
		}
		out = append(out, node)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no non-control-plane nodes found")
	}
	return out, nil
}

func (f *framework) waitForNodeResourceCapacity(ctx context.Context, nodeName, resourceName string) error {
	return wait.PollUntilContextTimeout(ctx, defaultPollInterval, f.timeout, true, func(ctx context.Context) (bool, error) {
		node, err := f.clientSet.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		quantity, ok := node.Status.Capacity[corev1.ResourceName(resourceName)]
		if !ok {
			return false, nil
		}
		return quantity.Value() > 0, nil
	})
}

func (f *framework) waitForNodeLabels(ctx context.Context, nodeName string, expected map[string]string) error {
	return wait.PollUntilContextTimeout(ctx, defaultPollInterval, f.timeout, true, func(ctx context.Context) (bool, error) {
		node, err := f.clientSet.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}

		for key, pattern := range expected {
			value, ok := node.Labels[key]
			if !ok {
				return false, nil
			}
			matched, err := regexp.MatchString(pattern, value)
			if err != nil {
				return false, fmt.Errorf("invalid regex pattern for %q: %w", key, err)
			}
			if !matched {
				return false, nil
			}
		}
		return true, nil
	})
}

func (f *framework) waitForNodeFeature(ctx context.Context, nodeName string) error {
	objectName := fmt.Sprintf("ix-features-%s", nodeName)
	return wait.PollUntilContextTimeout(ctx, defaultPollInterval, f.timeout, true, func(ctx context.Context) (bool, error) {
		_, err := f.nfdClient.NfdV1alpha1().NodeFeatures(f.testNamespace).Get(ctx, objectName, metav1.GetOptions{})
		if err != nil {
			if k8serrors.IsNotFound(err) {
				return false, nil
			}
			return false, err
		}
		return true, nil
	})
}

func (f *framework) waitForClusterScopedCustomResource(ctx context.Context, groupVersion, resource, objectName string) error {
	gv, err := schema.ParseGroupVersion(groupVersion)
	if err != nil {
		return fmt.Errorf("invalid groupVersion %q: %w", groupVersion, err)
	}
	gvr := gv.WithResource(resource)

	return wait.PollUntilContextTimeout(ctx, defaultPollInterval, f.timeout, true, func(ctx context.Context) (bool, error) {
		_, err := f.dynamicSet.Resource(gvr).Get(ctx, objectName, metav1.GetOptions{})
		if err != nil {
			if k8serrors.IsNotFound(err) || meta.IsNoMatchError(err) {
				return false, nil
			}
			return false, err
		}
		return true, nil
	})
}

func createOrUpdateJobsFromFile(ctx context.Context, client clientset.Interface, namespace, path string) ([]string, error) {
	jobs, err := loadJobsFromFile(path)
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(jobs))
	for _, job := range jobs {
		job.Namespace = namespace
		names = append(names, job.Name)

		_, err = client.BatchV1().Jobs(namespace).Get(ctx, job.Name, metav1.GetOptions{})
		if err == nil {
			if _, err := client.BatchV1().Jobs(namespace).Update(ctx, job, metav1.UpdateOptions{}); err != nil {
				return nil, fmt.Errorf("failed to update job %q: %w", job.Name, err)
			}
			continue
		}
		if !k8serrors.IsNotFound(err) {
			return nil, fmt.Errorf("failed to get job %q: %w", job.Name, err)
		}
		if _, err := client.BatchV1().Jobs(namespace).Create(ctx, job, metav1.CreateOptions{}); err != nil {
			return nil, fmt.Errorf("failed to create job %q: %w", job.Name, err)
		}
	}

	return names, nil
}

func waitForJobSuccess(ctx context.Context, client clientset.Interface, namespace, jobName string, timeout time.Duration) error {
	return wait.PollUntilContextTimeout(ctx, 5*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		job, err := client.BatchV1().Jobs(namespace).Get(ctx, jobName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if job.Status.Failed > 0 {
			return false, fmt.Errorf("job %s/%s has %d failed pods", namespace, jobName, job.Status.Failed)
		}
		return job.Status.Succeeded > 0, nil
	})
}

func loadJobsFromFile(path string) ([]*batchv1.Job, error) {
	objs, err := apiObjectsFromFile(path, k8sscheme.Codecs.UniversalDeserializer())
	if err != nil {
		return nil, fmt.Errorf("failed to decode yaml %q: %w", path, err)
	}

	jobs := make([]*batchv1.Job, 0, len(objs))
	for _, obj := range objs {
		job, ok := obj.(*batchv1.Job)
		if !ok {
			return nil, fmt.Errorf("unexpected object type %T in %q", obj, path)
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func apiObjectsFromFile(path string, decoder apiruntime.Decoder) ([]apiruntime.Object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	yamlDecoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)
	objs := []apiruntime.Object{}
	for {
		raw := apiruntime.RawExtension{}
		if err := yamlDecoder.Decode(&raw); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		raw.Raw = bytes.TrimSpace(raw.Raw)
		if len(raw.Raw) == 0 {
			continue
		}
		obj, _, err := decoder.Decode(raw.Raw, nil, nil)
		if err != nil {
			return nil, err
		}
		objs = append(objs, obj)
	}
	return objs, nil
}

func (f *framework) cleanupNodeLabels(ctx context.Context) {
	f.t.Helper()

	nodes, err := f.clientSet.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		f.t.Logf("failed to list nodes for cleanup: %v", err)
		return
	}

	for _, node := range nodes.Items {
		updated := node.DeepCopy()
		changed := false
		for key := range updated.Labels {
			if strings.HasPrefix(key, f.nodeLabelPrefix+"/") {
				delete(updated.Labels, key)
				changed = true
			}
		}
		if !changed {
			continue
		}
		if _, err := f.clientSet.CoreV1().Nodes().Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
			f.t.Logf("failed to cleanup labels on node %q: %v", node.Name, err)
		}
	}
}

func (f *framework) cleanupNodeFeatures(ctx context.Context) {
	f.t.Helper()

	list, err := f.nfdClient.NfdV1alpha1().NodeFeatures(f.testNamespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		if !k8serrors.IsNotFound(err) {
			f.t.Logf("failed to list nodefeatures for cleanup: %v", err)
		}
		return
	}

	for _, item := range list.Items {
		err := f.nfdClient.NfdV1alpha1().NodeFeatures(f.testNamespace).Delete(ctx, item.Name, metav1.DeleteOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			f.t.Logf("failed to delete nodefeature %q: %v", item.Name, err)
		}
	}
}

func mustRunE2E() bool {
	return strings.EqualFold(os.Getenv("E2E_RUN"), "true")
}

func defaultHelmChartPath(t *testing.T) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("failed to determine package path")
	}
	projectRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return filepath.Join(projectRoot, "deployment", "helm", "ix-device-plugin")
}

func buildConfigFromKubeconfig(path string) (*rest.Config, error) {
	if path == "" {
		return nil, fmt.Errorf("kubeconfig path is empty")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	return clientcmd.BuildConfigFromFlags("", path)
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func firstNonEmptyEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func parseBoolOrDefault(key string, def bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return def
	}
	b, err := strconv.ParseBool(value)
	if err != nil {
		return def
	}
	return b
}

func parseDurationSecondsOrDefault(key string, def time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return def
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return def
	}
	return time.Duration(seconds) * time.Second
}

func randomSuffix(length int) string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = letters[rand.Intn(len(letters))]
	}
	return string(b)
}

func hasControlPlaneTaint(taints []corev1.Taint) bool {
	for _, t := range taints {
		if t.Effect != corev1.TaintEffectNoSchedule {
			continue
		}
		if t.Key == "node-role.kubernetes.io/control-plane" || t.Key == "node-role.kubernetes.io/master" {
			return true
		}
	}
	return false
}
