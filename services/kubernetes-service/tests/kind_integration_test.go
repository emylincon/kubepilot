//go:build integration

// Package tests holds opt-in integration tests that run the Kubernetes service against a live
// local Kind cluster, using only the permissions in infrastructure/local/manifests/rbac.yaml.
//
// Run them from services/kubernetes-service with:
//
//	go test -race -tags=integration -count=1 ./tests/...
//
// The tests apply the RBAC manifest and leave it installed. Workloads are created in a temporary
// namespace that is deleted afterwards.
package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/util/yaml"
	clientgo "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/watchers"
)

const (
	defaultKindContext = "kind-kubepilot"
	kindContextPrefix  = "kind-"
	fieldManager       = "kubepilot-integration-tests"

	serviceAccountNamespace = "kubepilot"
	serviceAccountName      = "kubepilot-kubernetes-service"
	tokenLifetimeSeconds    = 15 * 60

	testClusterID   = "kind-integration"
	testClusterName = "Kind integration"

	testImage        = "busybox:1.36.1"
	healthyPodName   = "healthy-pod"
	crashingPodName  = "crashing-pod"
	deploymentName   = "web"
	serviceName      = "web"
	secretName       = "protected"
	healthyLogMarker = "healthy-log-marker"
	crashLogMarker   = "crash-log-marker"

	requestTimeout  = 10 * time.Second
	pollInterval    = 500 * time.Millisecond
	apiTimeout      = 30 * time.Second
	syncTimeout     = time.Minute
	workloadTimeout = 3 * time.Minute
)

var rbacManifestPath = filepath.Join("..", "..", "..", "infrastructure", "local", "manifests", "rbac.yaml")

// testEnv is the service under test and the cluster fixtures it reads.
type testEnv struct {
	// admin uses the developer's kubeconfig credentials and only manages fixtures.
	admin clientgo.Interface
	// restricted uses the least-privilege ServiceAccount token, as the service does.
	restricted clientgo.Interface
	server     *httptest.Server
	namespace  string
}

func TestKindIntegration(t *testing.T) {
	// Read the manifest first so that a missing file fails before anything in the cluster changes.
	manifest, err := os.ReadFile(rbacManifestPath)
	if err != nil {
		t.Fatalf("read RBAC manifest: %v", err)
	}

	adminConfig := loadKindConfig(t)
	admin, err := clientgo.NewForConfig(adminConfig)
	if err != nil {
		t.Fatalf("create admin clientset: %v", err)
	}
	applyRBACManifest(t, admin, manifest)

	env := &testEnv{admin: admin, namespace: createTestNamespace(t, admin)}
	createFixtures(t, env)

	restrictedConfig := serviceAccountConfig(t, admin, adminConfig)
	env.restricted, err = clientgo.NewForConfig(restrictedConfig)
	if err != nil {
		t.Fatalf("create ServiceAccount clientset: %v", err)
	}
	manager := startServer(t, env)

	t.Run("readiness fails before caches sync", func(t *testing.T) {
		expectError(t, env, "/api/v1/ready", http.StatusServiceUnavailable, "service_unavailable")
		expectError(t, env, "/api/v1/pods", http.StatusServiceUnavailable, "service_unavailable")
	})

	startInformers(t, manager)

	for _, tc := range []struct {
		name string
		run  func(*testing.T, *testEnv)
	}{
		{"cluster connectivity", testClusterConnectivity},
		{"namespace discovery", testNamespaceDiscovery},
		{"node discovery", testNodeDiscovery},
		{"pod discovery", testPodDiscovery},
		{"deployment discovery", testDeploymentDiscovery},
		{"service discovery", testServiceDiscovery},
		{"unhealthy pod detection", testUnhealthyPodDetection},
		{"workload health", testWorkloadHealth},
		{"container logs", testContainerLogs},
		{"events", testEvents},
		{"secret access is forbidden", testSecretAccessForbidden},
		{"write access is forbidden", testWriteAccessForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.run(t, env) })
	}
}

// --- Behaviour --------------------------------------------------------------------------------

func testClusterConnectivity(t *testing.T, env *testEnv) {
	health := getOK[models.HealthResponse](t, env, "/api/v1/health")
	if health.Status != "ok" || health.ClusterID != testClusterID {
		t.Errorf("unexpected health response: %+v", health)
	}

	ready := getOK[models.ReadinessResponse](t, env, "/api/v1/ready")
	if ready.Status != "ready" || ready.ClusterID != testClusterID {
		t.Errorf("unexpected readiness response: %+v", ready)
	}

	cluster := getOK[models.ClusterInfo](t, env, "/api/v1/cluster")
	if cluster.KubernetesVersion == "" {
		t.Error("expected a non-empty Kubernetes version")
	}
	if cluster.ClusterID != testClusterID || cluster.Name != testClusterName {
		t.Errorf("unexpected cluster identity: %+v", cluster)
	}

	clusters := getOK[models.ClusterListResponse](t, env, "/api/v1/clusters")
	if len(clusters.Clusters) != 1 || clusters.Clusters[0].ClusterID != testClusterID {
		t.Errorf("expected only cluster %q, got %+v", testClusterID, clusters.Clusters)
	}
}

func testNamespaceDiscovery(t *testing.T, env *testEnv) {
	list := getOK[models.ListResponse[models.Namespace]](t, env, "/api/v1/namespaces?limit=500")
	if list.ClusterID != testClusterID {
		t.Errorf("expected cluster_id %q, got %q", testClusterID, list.ClusterID)
	}
	if !slices.ContainsFunc(list.Items, func(n models.Namespace) bool { return n.Name == env.namespace }) {
		t.Errorf("expected namespace %q in the list", env.namespace)
	}
}

func testNodeDiscovery(t *testing.T, env *testEnv) {
	list := getOK[models.ListResponse[models.Node]](t, env, "/api/v1/nodes")
	if len(list.Items) == 0 {
		t.Fatal("expected at least one node")
	}
	for _, node := range list.Items {
		if node.Name == "" || node.KubeletVersion == "" || node.ClusterID != testClusterID {
			t.Errorf("node is missing required fields: %+v", node)
		}
	}
}

func testPodDiscovery(t *testing.T, env *testEnv) {
	podPath := fmt.Sprintf("/api/v1/pods/%s/%s", env.namespace, healthyPodName)
	listPath := "/api/v1/pods?namespace=" + env.namespace

	t.Run("detail returns the pod", func(t *testing.T) {
		pod := awaitOK(t, env, podPath, apiTimeout, func(p models.Pod) error {
			if p.Health != "healthy" {
				return fmt.Errorf("pod health is %q", p.Health)
			}
			return nil
		})
		if pod.Name != healthyPodName || pod.Namespace != env.namespace || pod.ClusterID != testClusterID {
			t.Errorf("unexpected pod identity: %+v", pod)
		}
		if pod.NodeName == "" {
			t.Error("expected a running pod to have a node name")
		}
	})

	t.Run("list is limited to the namespace", func(t *testing.T) {
		list := getOK[models.ListResponse[models.Pod]](t, env, listPath)
		if findPod(list.Items, healthyPodName) == nil {
			t.Errorf("expected pod %q in the list", healthyPodName)
		}
		for _, pod := range list.Items {
			if pod.Namespace != env.namespace {
				t.Errorf("pod %s/%s is outside the requested namespace", pod.Namespace, pod.Name)
			}
		}
	})

	t.Run("cursor returns the next page", func(t *testing.T) {
		first := getOK[models.ListResponse[models.Pod]](t, env, listPath+"&limit=1")
		if len(first.Items) != 1 || first.NextCursor == "" {
			t.Fatalf("expected one pod and a next cursor, got %+v", first)
		}
		second := getOK[models.ListResponse[models.Pod]](
			t, env, listPath+"&limit=1&cursor="+url.QueryEscape(first.NextCursor),
		)
		if len(second.Items) != 1 || second.Items[0].Name == first.Items[0].Name {
			t.Errorf("expected a different pod on the second page, got %+v", second.Items)
		}
	})

	t.Run("missing pod returns not found", func(t *testing.T) {
		expectError(t, env, fmt.Sprintf("/api/v1/pods/%s/missing", env.namespace),
			http.StatusNotFound, "pod_not_found")
	})
}

func testDeploymentDiscovery(t *testing.T, env *testEnv) {
	detailPath := fmt.Sprintf("/api/v1/deployments/%s/%s", env.namespace, deploymentName)

	deployment := awaitOK(t, env, detailPath, apiTimeout, func(d models.Deployment) error {
		if d.Health != "healthy" {
			return fmt.Errorf("deployment health is %q", d.Health)
		}
		return nil
	})
	if deployment.Name != deploymentName || deployment.Namespace != env.namespace ||
		deployment.ClusterID != testClusterID {
		t.Errorf("unexpected deployment identity: %+v", deployment)
	}
	if deployment.ReadyReplicas != 1 || !slices.Equal(deployment.Images, []string{testImage}) {
		t.Errorf("unexpected deployment state: %+v", deployment)
	}

	list := getOK[models.ListResponse[models.Deployment]](
		t, env, "/api/v1/deployments?namespace="+env.namespace,
	)
	if len(list.Items) != 1 || list.Items[0].Name != deploymentName {
		t.Errorf("expected only deployment %q, got %+v", deploymentName, list.Items)
	}

	history := getOK[models.DeploymentHistory](t, env, detailPath+"/history")
	if history.CurrentRevision != 1 || len(history.Revisions) != 1 {
		t.Fatalf("expected only revision 1, got %+v", history)
	}
	revision := history.Revisions[0]
	if revision.Revision != 1 || !revision.IsCurrent ||
		!strings.HasPrefix(revision.ReplicaSet, deploymentName+"-") {
		t.Errorf("unexpected revision: %+v", revision)
	}

	missingPath := fmt.Sprintf("/api/v1/deployments/%s/missing", env.namespace)
	expectError(t, env, missingPath, http.StatusNotFound, "deployment_not_found")
	expectError(t, env, missingPath+"/history", http.StatusNotFound, "deployment_not_found")
}

func testServiceDiscovery(t *testing.T, env *testEnv) {
	list := getOK[models.ListResponse[models.Service]](
		t, env, "/api/v1/services?namespace="+env.namespace,
	)
	if len(list.Items) != 1 || list.Items[0].Name != serviceName ||
		list.Items[0].ClusterID != testClusterID {
		t.Errorf("expected only service %q, got %+v", serviceName, list.Items)
	}

	endpoints := awaitOK(
		t, env, fmt.Sprintf("/api/v1/services/%s/%s/endpoints", env.namespace, serviceName), apiTimeout,
		func(e models.ServiceEndpoints) error {
			if e.ReadyAddresses != 1 {
				return fmt.Errorf("service has %d ready addresses, want 1", e.ReadyAddresses)
			}
			return nil
		},
	)
	if endpoints.ServiceName != serviceName || endpoints.ClusterID != testClusterID {
		t.Errorf("unexpected endpoints identity: %+v", endpoints)
	}

	expectError(t, env, fmt.Sprintf("/api/v1/services/%s/missing/endpoints", env.namespace),
		http.StatusNotFound, "endpoints_not_found")
}

func testUnhealthyPodDetection(t *testing.T, env *testEnv) {
	list := awaitRestartedCrashingPod(t, env)
	if findPod(list.Items, healthyPodName) != nil {
		t.Errorf("healthy pod %q was reported as unhealthy", healthyPodName)
	}
}

func testWorkloadHealth(t *testing.T, env *testEnv) {
	// The crashing pod is briefly not unhealthy while its container restarts, so poll.
	summary := awaitOK(
		t, env, "/api/v1/workloads/health?namespace="+env.namespace, workloadTimeout,
		func(s models.WorkloadHealthSummary) error {
			if s.OverallHealth != "unhealthy" || s.Pods.Unhealthy != 1 || s.Pods.Healthy != 2 {
				return fmt.Errorf("unexpected summary: %+v", s)
			}
			return nil
		},
	)
	if summary.Pods.Total != 3 || summary.Deployments.Total != 1 || summary.Deployments.Healthy != 1 {
		t.Errorf("unexpected workload counts: %+v", summary)
	}
	if summary.Namespace != env.namespace || summary.ClusterID != testClusterID {
		t.Errorf("unexpected summary scope: %+v", summary)
	}

	empty := getOK[models.WorkloadHealthSummary](
		t, env, "/api/v1/workloads/health?namespace="+env.namespace+"-missing",
	)
	if empty.OverallHealth != "healthy" || empty.Pods.Total != 0 || empty.Deployments.Total != 0 {
		t.Errorf("expected an empty healthy summary for a missing namespace, got %+v", empty)
	}
}

func testContainerLogs(t *testing.T, env *testEnv) {
	logsPath := func(pod string) string {
		return fmt.Sprintf("/api/v1/pods/%s/%s/logs", env.namespace, pod)
	}

	t.Run("previous logs of a crashed container", func(t *testing.T) {
		awaitRestartedCrashingPod(t, env)
		// Kubernetes can briefly have no previous instance while it replaces the container.
		logs := awaitOK(t, env, logsPath(crashingPodName)+"?previous=true", apiTimeout,
			func(l models.PodLogs) error {
				if !strings.Contains(l.Logs, crashLogMarker) {
					return fmt.Errorf("logs do not contain %q", crashLogMarker)
				}
				return nil
			},
		)
		if !logs.Previous || logs.Pod != crashingPodName || logs.ClusterID != testClusterID {
			t.Errorf("unexpected log metadata: %+v", logs)
		}
	})

	t.Run("current logs of a running container", func(t *testing.T) {
		logs := getOK[models.PodLogs](t, env, logsPath(healthyPodName))
		if logs.Previous || !strings.Contains(logs.Logs, healthyLogMarker) {
			t.Errorf("expected current logs containing %q, got %+v", healthyLogMarker, logs)
		}
	})

	t.Run("previous logs without a restart", func(t *testing.T) {
		expectError(t, env, logsPath(healthyPodName)+"?previous=true",
			http.StatusNotFound, "previous_logs_unavailable")
	})

	t.Run("missing pod", func(t *testing.T) {
		expectError(t, env, logsPath("missing"), http.StatusNotFound, "pod_not_found")
	})
}

func testEvents(t *testing.T, env *testEnv) {
	list := awaitOK(
		t, env, "/api/v1/events?limit=500&namespace="+env.namespace, apiTimeout,
		func(l models.ListResponse[models.Event]) error {
			if !slices.ContainsFunc(l.Items, func(e models.Event) bool {
				return e.InvolvedObject.Kind == "Pod" && e.InvolvedObject.Name == crashingPodName
			}) {
				return fmt.Errorf("no event for pod %q in %d events", crashingPodName, len(l.Items))
			}
			return nil
		},
	)
	for _, event := range list.Items {
		if event.Namespace != env.namespace || event.ClusterID != testClusterID {
			t.Errorf("event is outside the requested scope: %+v", event)
		}
	}
}

func testSecretAccessForbidden(t *testing.T, env *testEnv) {
	// The Secret must exist, so that a permitted read would succeed instead of returning 404.
	if _, err := env.admin.CoreV1().Secrets(env.namespace).Get(
		t.Context(), secretName, metav1.GetOptions{},
	); err != nil {
		t.Fatalf("read fixture Secret as admin: %v", err)
	}

	secrets := env.restricted.CoreV1().Secrets(env.namespace)
	expectForbidden(t, []forbiddenCall{
		{"list in namespace", func(ctx context.Context) error {
			_, err := secrets.List(ctx, metav1.ListOptions{})
			return err
		}},
		{"list in all namespaces", func(ctx context.Context) error {
			_, err := env.restricted.CoreV1().Secrets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
			return err
		}},
		{"get", func(ctx context.Context) error {
			_, err := secrets.Get(ctx, secretName, metav1.GetOptions{})
			return err
		}},
		{"watch", func(ctx context.Context) error {
			watcher, err := secrets.Watch(ctx, metav1.ListOptions{})
			if err == nil {
				watcher.Stop()
			}
			return err
		}},
	})
}

func testWriteAccessForbidden(t *testing.T, env *testEnv) {
	// Authorization runs before dry-run handling, so a permission regression fails the test
	// without changing the fixtures.
	dryRun := []string{metav1.DryRunAll}
	patch := []byte(`{"metadata":{"labels":{"integration-test":"write"}}}`)
	core, apps := env.restricted.CoreV1(), env.restricted.AppsV1()

	expectForbidden(t, []forbiddenCall{
		{"create pod", func(ctx context.Context) error {
			_, err := core.Pods(env.namespace).Create(
				ctx, newPod("denied", "true"), metav1.CreateOptions{DryRun: dryRun},
			)
			return err
		}},
		{"patch pod", func(ctx context.Context) error {
			_, err := core.Pods(env.namespace).Patch(
				ctx, healthyPodName, types.MergePatchType, patch, metav1.PatchOptions{DryRun: dryRun},
			)
			return err
		}},
		{"delete pod", func(ctx context.Context) error {
			return core.Pods(env.namespace).Delete(ctx, healthyPodName, metav1.DeleteOptions{DryRun: dryRun})
		}},
		{"delete pod collection", func(ctx context.Context) error {
			return core.Pods(env.namespace).DeleteCollection(
				ctx, metav1.DeleteOptions{DryRun: dryRun}, metav1.ListOptions{},
			)
		}},
		{"patch deployment", func(ctx context.Context) error {
			_, err := apps.Deployments(env.namespace).Patch(
				ctx, deploymentName, types.MergePatchType, patch, metav1.PatchOptions{DryRun: dryRun},
			)
			return err
		}},
		{"delete namespace", func(ctx context.Context) error {
			return core.Namespaces().Delete(ctx, env.namespace, metav1.DeleteOptions{DryRun: dryRun})
		}},
	})
}

// --- Assertions and HTTP ------------------------------------------------------------------------

type forbiddenCall struct {
	name string
	call func(context.Context) error
}

func expectForbidden(t *testing.T, calls []forbiddenCall) {
	t.Helper()
	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), requestTimeout)
			defer cancel()
			if err := tc.call(ctx); !apierrors.IsForbidden(err) {
				t.Errorf("expected 403 Forbidden, got: %v", err)
			}
		})
	}
}

// fetch requests path and decodes the response, failing unless the status is wantStatus.
func fetch[T any](ctx context.Context, env *testEnv, path string, wantStatus int) (T, error) {
	var result T
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, env.server.URL+path, nil)
	if err != nil {
		return result, fmt.Errorf("build request: %w", err)
	}
	response, err := env.server.Client().Do(request)
	if err != nil {
		return result, fmt.Errorf("GET %s: %w", path, err)
	}
	defer func() { _ = response.Body.Close() }()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return result, fmt.Errorf("read response of GET %s: %w", path, err)
	}
	if response.StatusCode != wantStatus {
		return result, fmt.Errorf("GET %s: got status %d, want %d: %s", path, response.StatusCode, wantStatus, body)
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return result, fmt.Errorf("decode response of GET %s: %w", path, err)
	}
	return result, nil
}

func getOK[T any](t *testing.T, env *testEnv, path string) T {
	t.Helper()
	result, err := fetch[T](t.Context(), env, path, http.StatusOK)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// awaitOK polls path until it returns 200 and check accepts the response. Informer caches and
// Kubernetes controllers are eventually consistent.
func awaitOK[T any](
	t *testing.T, env *testEnv, path string, timeout time.Duration, check func(T) error,
) T {
	t.Helper()
	var result T
	eventually(t, "GET "+path, timeout, func(ctx context.Context) error {
		var err error
		if result, err = fetch[T](ctx, env, path, http.StatusOK); err != nil {
			return err
		}
		return check(result)
	})
	return result
}

func expectError(t *testing.T, env *testEnv, path string, wantStatus int, wantCode string) {
	t.Helper()
	response, err := fetch[models.ErrorResponse](t.Context(), env, path, wantStatus)
	if err != nil {
		t.Error(err)
		return
	}
	if response.Error.Code != wantCode {
		t.Errorf("GET %s: expected error code %q, got %q", path, wantCode, response.Error.Code)
	}
	if response.Error.RequestID == "" {
		t.Errorf("GET %s: expected a request_id in the error", path)
	}
}

// eventually polls check until it succeeds, and reports its last error if timeout expires.
func eventually(t *testing.T, description string, timeout time.Duration, check func(context.Context) error) {
	t.Helper()
	var lastErr error
	err := wait.PollUntilContextTimeout(t.Context(), pollInterval, timeout, true,
		func(ctx context.Context) (bool, error) {
			lastErr = check(ctx)
			return lastErr == nil, nil
		},
	)
	if err != nil {
		t.Fatalf("%s: %v; last error: %v", description, err, lastErr)
	}
}

func findPod(pods []models.Pod, name string) *models.Pod {
	index := slices.IndexFunc(pods, func(p models.Pod) bool { return p.Name == name })
	if index < 0 {
		return nil
	}
	return &pods[index]
}

// awaitRestartedCrashingPod waits until the unhealthy filter returns the crashing pod after a
// restart. Checking the status matters because a pod that is merely Pending is also unhealthy.
func awaitRestartedCrashingPod(t *testing.T, env *testEnv) models.ListResponse[models.Pod] {
	t.Helper()
	return awaitOK(
		t, env, "/api/v1/pods?status=unhealthy&namespace="+env.namespace, workloadTimeout,
		func(l models.ListResponse[models.Pod]) error {
			pod := findPod(l.Items, crashingPodName)
			if pod == nil {
				return fmt.Errorf("pod %q is not reported as unhealthy", crashingPodName)
			}
			if pod.Status != "CrashLoopBackOff" || pod.RestartCount < 1 {
				return fmt.Errorf("pod has status %q and %d restarts", pod.Status, pod.RestartCount)
			}
			return nil
		},
	)
}

// --- Cluster setup --------------------------------------------------------------------------------

// loadKindConfig loads the kubeconfig and refuses any cluster that is not a local Kind cluster,
// because the tests create cluster-scoped objects with the developer's own credentials.
func loadKindConfig(t *testing.T) *rest.Config {
	t.Helper()
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	raw, err := rules.Load()
	if err != nil {
		t.Fatalf("load kubeconfig: %v", err)
	}

	contextName := strings.TrimSpace(os.Getenv("KUBERNETES_CONTEXT"))
	if contextName == "" {
		contextName = raw.CurrentContext
	}
	if contextName == "" {
		contextName = defaultKindContext
	}
	if !strings.HasPrefix(contextName, kindContextPrefix) {
		t.Fatalf("refusing to use context %q: it is not a Kind context; set KUBERNETES_CONTEXT=%s",
			contextName, defaultKindContext)
	}

	config, err := clientcmd.NewNonInteractiveClientConfig(
		*raw, contextName, &clientcmd.ConfigOverrides{}, rules,
	).ClientConfig()
	if err != nil {
		t.Fatalf("load context %q (run `make cluster-create` first): %v", contextName, err)
	}
	server, err := url.Parse(config.Host)
	if err != nil {
		t.Fatalf("parse API server URL of context %q: %v", contextName, err)
	}
	ip := net.ParseIP(server.Hostname())
	if server.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		t.Fatalf("refusing to use context %q: API server %q is not on this machine", contextName, server.Host)
	}
	return config
}

// applyRBACManifest applies the manifest server-side, so that permissions left by an earlier
// version are replaced. It accepts only the four expected kinds.
func applyRBACManifest(t *testing.T, admin clientgo.Interface, manifest []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), apiTimeout)
	defer cancel()

	options := metav1.PatchOptions{FieldManager: fieldManager, Force: new(true)}
	reader := yaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(manifest)))
	applied := 0
	for {
		document, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read RBAC manifest document: %v", err)
		}
		body, err := yaml.ToJSON(document)
		if err != nil {
			t.Fatalf("parse RBAC manifest document: %v", err)
		}
		if string(body) == "null" {
			continue // The document holds only comments or whitespace.
		}
		object, _, err := scheme.Codecs.UniversalDeserializer().Decode(body, nil, nil)
		if err != nil {
			t.Fatalf("decode RBAC manifest document: %v", err)
		}

		switch typed := object.(type) {
		case *corev1.Namespace:
			_, err = admin.CoreV1().Namespaces().Patch(ctx, typed.Name, types.ApplyPatchType, body, options)
		case *corev1.ServiceAccount:
			_, err = admin.CoreV1().ServiceAccounts(typed.Namespace).Patch(
				ctx, typed.Name, types.ApplyPatchType, body, options,
			)
		case *rbacv1.ClusterRole:
			_, err = admin.RbacV1().ClusterRoles().Patch(ctx, typed.Name, types.ApplyPatchType, body, options)
		case *rbacv1.ClusterRoleBinding:
			_, err = admin.RbacV1().ClusterRoleBindings().Patch(
				ctx, typed.Name, types.ApplyPatchType, body, options,
			)
		default:
			t.Fatalf("RBAC manifest contains unexpected object %T", object)
		}
		if err != nil {
			t.Fatalf("apply %T from RBAC manifest: %v", object, err)
		}
		applied++
	}
	if applied != 4 {
		t.Fatalf("expected 4 objects in the RBAC manifest, applied %d", applied)
	}
}

func createTestNamespace(t *testing.T, admin clientgo.Interface) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), apiTimeout)
	defer cancel()

	namespace, err := admin.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{GenerateName: "kubepilot-it-"},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("create test namespace: %v", err)
	}
	t.Cleanup(func() {
		// t.Context is already cancelled when cleanup functions run.
		cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), apiTimeout)
		defer cancelCleanup()
		if err := admin.CoreV1().Namespaces().Delete(
			cleanupCtx, namespace.Name, metav1.DeleteOptions{},
		); err != nil && !apierrors.IsNotFound(err) {
			t.Errorf("delete test namespace %s: %v", namespace.Name, err)
		}
	})
	return namespace.Name
}

// createFixtures creates the test workloads and waits for the healthy ones to become ready.
func createFixtures(t *testing.T, env *testEnv) {
	t.Helper()
	core := env.admin.CoreV1()

	// Pod creation is rejected until the controller has created the default ServiceAccount.
	eventually(t, "wait for default ServiceAccount", apiTimeout, func(ctx context.Context) error {
		_, err := core.ServiceAccounts(env.namespace).Get(ctx, "default", metav1.GetOptions{})
		return err
	})

	ctx, cancel := context.WithTimeout(t.Context(), apiTimeout)
	defer cancel()

	if _, err := core.Secrets(env.namespace).Create(ctx, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: secretName},
		StringData: map[string]string{"example": "not-a-real-secret"},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create Secret: %v", err)
	}

	for _, pod := range []*corev1.Pod{
		newPod(healthyPodName, "echo "+healthyLogMarker+" && sleep 3600"),
		newPod(crashingPodName, "echo "+crashLogMarker+" && exit 1"),
	} {
		if _, err := core.Pods(env.namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
			t.Fatalf("create pod %s: %v", pod.Name, err)
		}
	}

	labels := map[string]string{"app": deploymentName}
	if _, err := env.admin.AppsV1().Deployments(env.namespace).Create(ctx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: deploymentName, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: new(int32(1)),
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       newPod(deploymentName, "sleep 3600").Spec,
			},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create deployment: %v", err)
	}

	if _, err := core.Services(env.namespace).Create(ctx, &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: serviceName, Labels: labels},
		Spec: corev1.ServiceSpec{
			Selector: labels,
			Ports:    []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create service: %v", err)
	}

	eventually(t, "wait for healthy fixtures", workloadTimeout, func(ctx context.Context) error {
		pod, err := core.Pods(env.namespace).Get(ctx, healthyPodName, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
			return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
		}) {
			return fmt.Errorf("pod %s is not ready (phase %s)", pod.Name, pod.Status.Phase)
		}
		deployment, err := env.admin.AppsV1().Deployments(env.namespace).Get(
			ctx, deploymentName, metav1.GetOptions{},
		)
		if err != nil {
			return err
		}
		if deployment.Status.AvailableReplicas != 1 {
			return fmt.Errorf("deployment %s is not available", deployment.Name)
		}
		return nil
	})
}

// newPod returns an unprivileged pod that runs script in a single container.
func newPod(name, script string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: corev1.PodSpec{
			AutomountServiceAccountToken:  new(false),
			TerminationGracePeriodSeconds: new(int64(0)),
			Containers: []corev1.Container{{
				Name:    "main",
				Image:   testImage,
				Command: []string{"sh", "-c", script},
				SecurityContext: &corev1.SecurityContext{
					AllowPrivilegeEscalation: new(false),
					RunAsNonRoot:             new(true),
					RunAsUser:                new(int64(65534)),
				},
			}},
		},
	}
}

// serviceAccountConfig returns a config that authenticates only with a short-lived token for the
// service's own ServiceAccount.
func serviceAccountConfig(t *testing.T, admin clientgo.Interface, adminConfig *rest.Config) *rest.Config {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), apiTimeout)
	defer cancel()

	token, err := admin.CoreV1().ServiceAccounts(serviceAccountNamespace).CreateToken(
		ctx,
		serviceAccountName,
		&authenticationv1.TokenRequest{
			Spec: authenticationv1.TokenRequestSpec{ExpirationSeconds: new(int64(tokenLifetimeSeconds))},
		},
		metav1.CreateOptions{},
	)
	if err != nil {
		t.Fatalf("create ServiceAccount token: %v", err)
	}
	// AnonymousClientConfig drops the admin client certificate, which would otherwise be sent
	// alongside the token and could hide missing permissions.
	config := rest.AnonymousClientConfig(adminConfig)
	config.BearerToken = token.Status.Token
	return config
}

// --- Service wiring -------------------------------------------------------------------------------

// startServer serves the API with the restricted clientset. Its informers are not started yet.
func startServer(t *testing.T, env *testEnv) *watchers.Manager {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn}))
	client := kubernetes.NewClient(env.restricted, requestTimeout)
	manager, err := watchers.NewManager(client.WatchClientset(), 0, logger)
	if err != nil {
		t.Fatalf("create informer manager: %v", err)
	}
	readiness := api.NewKubernetesReadiness(api.NewAtomicReadiness(true), client).
		WithCacheSyncer(manager).
		WithLogger(logger)
	env.server = httptest.NewServer(
		api.NewRouter(logger, testClusterID, readiness, buildHandlers(logger, client, manager)),
	)
	t.Cleanup(env.server.Close)
	return manager
}

func startInformers(t *testing.T, manager *watchers.Manager) {
	t.Helper()
	informerCtx, stopInformers := context.WithCancel(context.Background())
	t.Cleanup(func() {
		stopInformers()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), apiTimeout)
		defer cancel()
		if err := manager.Shutdown(shutdownCtx); err != nil {
			t.Errorf("stop informers: %v", err)
		}
	})
	manager.Start(informerCtx)

	syncCtx, cancel := context.WithTimeout(t.Context(), syncTimeout)
	defer cancel()
	if err := manager.WaitForCacheSync(syncCtx); err != nil {
		t.Fatalf("sync informer caches with ServiceAccount permissions: %v", err)
	}
}

// buildHandlers mirrors buildHandlers in cmd/server, which a main package cannot export.
func buildHandlers(logger *slog.Logger, client *kubernetes.Client, manager *watchers.Manager) api.Handlers {
	clientset := client.Clientset()
	return api.Handlers{
		Cluster: api.NewClusterHandler(logger, testClusterID, testClusterName, client),
		Namespace: api.NewNamespaceHandler(logger, resources.NewNamespaceService(
			clientset.CoreV1().Namespaces(), testClusterID, requestTimeout,
		)),
		Node: api.NewNodeHandler(logger, resources.NewNodeService(manager.Nodes(), manager, testClusterID)),
		Pod:  api.NewPodHandler(logger, resources.NewPodService(manager.Pods(), manager, testClusterID)),
		Deployment: api.NewDeploymentHandler(logger, resources.NewDeploymentService(
			manager.Deployments(), replicaSetClient{clientset}, manager, testClusterID, requestTimeout,
		)),
		Service: api.NewServiceHandler(logger, resources.NewServiceService(
			serviceClient{clientset}, endpointsClient{clientset}, testClusterID, requestTimeout,
		)),
		WorkloadHealth: api.NewWorkloadHealthHandler(logger, resources.NewWorkloadHealthService(
			manager.Pods(), manager.Deployments(), manager, testClusterID,
		)),
		PodLogs: api.NewPodLogsHandler(logger, resources.NewPodLogsService(
			manager.Pods(), podLogClient{clientset}, manager, testClusterID, requestTimeout,
		)),
		Event: api.NewEventHandler(logger, resources.NewEventService(manager.Events(), manager, testClusterID)),
	}
}

type replicaSetClient struct{ clientset clientgo.Interface }

func (c replicaSetClient) List(
	ctx context.Context, namespace string, opts metav1.ListOptions,
) (*appsv1.ReplicaSetList, error) {
	return c.clientset.AppsV1().ReplicaSets(namespace).List(ctx, opts)
}

type serviceClient struct{ clientset clientgo.Interface }

func (c serviceClient) List(
	ctx context.Context, namespace string, opts metav1.ListOptions,
) (*corev1.ServiceList, error) {
	return c.clientset.CoreV1().Services(namespace).List(ctx, opts)
}

type endpointsClient struct{ clientset clientgo.Interface }

func (c endpointsClient) Get(
	ctx context.Context, namespace, name string, opts metav1.GetOptions,
) (*corev1.Endpoints, error) { //nolint:staticcheck // The Phase 1 endpoints API reads core/v1 Endpoints.
	return c.clientset.CoreV1().Endpoints(namespace).Get(ctx, name, opts)
}

type podLogClient struct{ clientset clientgo.Interface }

func (c podLogClient) GetLogs(
	ctx context.Context, namespace, name string, opts *corev1.PodLogOptions,
) (io.ReadCloser, error) {
	return c.clientset.CoreV1().Pods(namespace).GetLogs(name, opts).Stream(ctx)
}
