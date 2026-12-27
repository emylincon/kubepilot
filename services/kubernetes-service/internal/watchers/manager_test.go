package watchers_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/watchers"
)

const (
	testNamespace = "payments"
	testResync    = 5 * time.Minute
	// syncTimeout exceeds several client-go retry backoffs. Inside a synctest bubble it elapses on a
	// fake clock, so it costs no real time.
	syncTimeout = time.Minute
)

// watchedResources lists every resource the manager must cache.
var watchedResources = []string{"pods", "deployments", "nodes", "events"}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newPod(name string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name}}
}

func newDeployment(name string) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name}}
}

func newNode(name string) *corev1.Node {
	return &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name}}
}

func newEvent(name string) *corev1.Event {
	return &corev1.Event{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name}}
}

func newManager(t *testing.T, clientset *fake.Clientset, logger *slog.Logger) *watchers.Manager {
	t.Helper()

	manager, err := watchers.NewManager(clientset, testResync, logger)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return manager
}

// startManager starts manager and stops it when the test ends. In a synctest bubble, any goroutine
// that outlives Shutdown fails the test.
func startManager(t *testing.T, manager *watchers.Manager) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		_ = manager.Shutdown(context.Background())
	})
	manager.Start(ctx)
}

func waitForSync(t *testing.T, manager *watchers.Manager) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	defer cancel()
	if err := manager.WaitForCacheSync(ctx); err != nil {
		t.Fatalf("expected caches to sync, got %v", err)
	}
}

// assertCached checks that each lister returns the object called name.
func assertCached(t *testing.T, manager *watchers.Manager, name string) {
	t.Helper()

	if _, err := manager.Pods().Pods(testNamespace).Get(name); err != nil {
		t.Errorf("expected cached pod %q, got %v", name, err)
	}
	if _, err := manager.Deployments().Deployments(testNamespace).Get(name); err != nil {
		t.Errorf("expected cached deployment %q, got %v", name, err)
	}
	if _, err := manager.Nodes().Get(name); err != nil {
		t.Errorf("expected cached node %q, got %v", name, err)
	}
	if _, err := manager.Events().Events(testNamespace).Get(name); err != nil {
		t.Errorf("expected cached event %q, got %v", name, err)
	}
}

func createAll(t *testing.T, clientset *fake.Clientset, name string) {
	t.Helper()

	ctx := context.Background()
	opts := metav1.CreateOptions{}
	_, podErr := clientset.CoreV1().Pods(testNamespace).Create(ctx, newPod(name), opts)
	_, deploymentErr := clientset.AppsV1().Deployments(testNamespace).Create(ctx, newDeployment(name), opts)
	_, nodeErr := clientset.CoreV1().Nodes().Create(ctx, newNode(name), opts)
	_, eventErr := clientset.CoreV1().Events(testNamespace).Create(ctx, newEvent(name), opts)
	if err := errors.Join(podErr, deploymentErr, nodeErr, eventErr); err != nil {
		t.Fatalf("failed to create resources: %v", err)
	}
}

func TestNewManagerValidatesArguments(t *testing.T) {
	t.Parallel()

	t.Run("nil clientset", func(t *testing.T) {
		t.Parallel()

		if manager, err := watchers.NewManager(nil, testResync, discardLogger()); err == nil || manager != nil {
			t.Errorf("expected an error and no manager, got %v and %v", manager, err)
		}
	})

	tests := []struct {
		name    string
		resync  time.Duration
		wantErr bool
	}{
		{"negative resync", -time.Nanosecond, true},
		{"resync disabled", 0, false},
		{"positive resync", testResync, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			manager, err := watchers.NewManager(fake.NewClientset(), tc.resync, discardLogger())
			if (err != nil) != tc.wantErr {
				t.Fatalf("expected error presence %t, got %v", tc.wantErr, err)
			}
			if (manager == nil) != tc.wantErr {
				t.Errorf("expected nil manager %t, got %v", tc.wantErr, manager)
			}
		})
	}
}

func TestManagerCachesExistingResources(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		clientset := fake.NewClientset(newPod("api"), newDeployment("api"), newNode("api"), newEvent("api"))
		manager := newManager(t, clientset, discardLogger())
		if manager.HasSynced() {
			t.Error("expected caches not to be synced before Start")
		}

		startManager(t, manager)
		waitForSync(t, manager)

		if !manager.HasSynced() {
			t.Error("expected HasSynced to be true after WaitForCacheSync succeeds")
		}
		assertCached(t, manager, "api")
	})
}

func TestManagerSyncsEmptyCluster(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		manager := newManager(t, fake.NewClientset(), discardLogger())
		startManager(t, manager)
		waitForSync(t, manager)

		if !manager.HasSynced() {
			t.Error("expected an empty cluster to count as synced")
		}
		pods, err := manager.Pods().List(labels.Everything())
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(pods) != 0 {
			t.Errorf("expected no pods, got %d", len(pods))
		}
	})
}

func TestManagerReflectsClusterChanges(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		clientset := fake.NewClientset(newPod("api"))
		manager := newManager(t, clientset, discardLogger())
		startManager(t, manager)
		waitForSync(t, manager)
		// Caches sync before their watches open, so let every informer settle first.
		synctest.Wait()

		createAll(t, clientset, "worker")
		updated := newPod("api")
		updated.Status.Phase = corev1.PodRunning
		if _, err := clientset.CoreV1().Pods(testNamespace).Update(context.Background(), updated, metav1.UpdateOptions{}); err != nil {
			t.Fatalf("failed to update pod: %v", err)
		}
		synctest.Wait()

		assertCached(t, manager, "worker")
		pod, err := manager.Pods().Pods(testNamespace).Get("api")
		if err != nil {
			t.Fatalf("expected cached pod, got %v", err)
		}
		if pod.Status.Phase != corev1.PodRunning {
			t.Errorf("expected updated phase %q, got %q", corev1.PodRunning, pod.Status.Phase)
		}

		if err := clientset.CoreV1().Pods(testNamespace).Delete(context.Background(), "api", metav1.DeleteOptions{}); err != nil {
			t.Fatalf("failed to delete pod: %v", err)
		}
		synctest.Wait()

		pods, err := manager.Pods().List(labels.Everything())
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(pods) != 1 || pods[0].Name != "worker" {
			t.Errorf("expected only pod worker after deletion, got %v", pods)
		}
	})
}

func TestManagerIsNotSyncedUntilEveryResourceSyncs(t *testing.T) {
	t.Parallel()

	for _, resource := range watchedResources {
		t.Run(resource, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				clientset := fake.NewClientset()
				clientset.PrependReactor("list", resource, func(k8stesting.Action) (bool, runtime.Object, error) {
					return true, nil, errors.New("list unavailable")
				})
				manager := newManager(t, clientset, discardLogger())
				startManager(t, manager)

				ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
				defer cancel()
				if err := manager.WaitForCacheSync(ctx); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("expected context.DeadlineExceeded, got %v", err)
				}
				if manager.HasSynced() {
					t.Errorf("expected HasSynced to be false while %s cannot be listed", resource)
				}
			})
		})
	}
}

// This test runs on the real clock because the fake clientset holds a mutex while a reactor blocks,
// which synctest does not treat as idle.
func TestWaitForCacheSyncStopsWhenListBlocks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		newContext func() (context.Context, context.CancelFunc)
		want       error
	}{
		{"timeout", func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 20*time.Millisecond)
		}, context.DeadlineExceeded},
		{"cancellation", func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx, cancel
		}, context.Canceled},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			release := make(chan struct{})
			clientset := fake.NewClientset()
			clientset.PrependReactor("list", "*", func(k8stesting.Action) (bool, runtime.Object, error) {
				<-release
				return false, nil, nil
			})
			manager := newManager(t, clientset, discardLogger())
			startManager(t, manager)
			// Registered after startManager so that the list is released before Shutdown waits.
			t.Cleanup(func() { close(release) })

			ctx, cancel := tc.newContext()
			defer cancel()
			if err := manager.WaitForCacheSync(ctx); !errors.Is(err, tc.want) {
				t.Errorf("expected %v, got %v", tc.want, err)
			}
			if manager.HasSynced() {
				t.Error("expected HasSynced to be false while lists are blocked")
			}
		})
	}
}

func TestWaitForCacheSyncFailsWhenNotStarted(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		manager := newManager(t, fake.NewClientset(), discardLogger())
		ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
		defer cancel()

		// The factory only waits for started informers, so it would report success here.
		if err := manager.WaitForCacheSync(ctx); err == nil {
			t.Error("expected an error when informers were never started, got nil")
		}
	})
}

func TestManagerStartIsIdempotent(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		clientset := fake.NewClientset()
		manager := newManager(t, clientset, discardLogger())
		ctx, cancel := context.WithCancel(context.Background())
		defer func() { _ = manager.Shutdown(context.Background()) }()
		defer cancel()
		manager.Start(ctx)
		manager.Start(ctx)
		waitForSync(t, manager)
		synctest.Wait()

		lists := map[string]int{}
		for _, action := range clientset.Actions() {
			if action.GetVerb() == "list" {
				lists[action.GetResource().Resource]++
			}
		}
		for _, resource := range watchedResources {
			if lists[resource] != 1 {
				t.Errorf("expected %s to be listed once, got %d", resource, lists[resource])
			}
		}
	})
}

func TestManagerRecoversFromWatchErrors(t *testing.T) {
	t.Parallel()

	for _, resource := range watchedResources {
		t.Run(resource, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				var logs bytes.Buffer
				logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
				clientset := fake.NewClientset()
				failWatchOnce(clientset, resource)
				manager := newManager(t, clientset, logger)
				startManager(t, manager)
				waitForSync(t, manager)
				synctest.Wait()

				if logs.Len() == 0 {
					t.Errorf("expected the %s watch error to be logged at warn level or above", resource)
				}

				// Created while the watch is down, so only a reconnect can deliver it.
				createAll(t, clientset, "worker")
				time.Sleep(syncTimeout) // Advances the bubble's fake clock past the retry backoff.
				synctest.Wait()

				assertCached(t, manager, "worker")
				if !manager.HasSynced() {
					t.Error("expected caches to stay synced after a transient watch error")
				}
			})
		})
	}
}

func TestManagerWithNilLoggerSurvivesWatchErrors(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		clientset := fake.NewClientset()
		failWatchOnce(clientset, "pods")
		manager := newManager(t, clientset, nil)
		startManager(t, manager)
		waitForSync(t, manager)
		synctest.Wait()
	})
}

// failWatchOnce rejects the first watch of resource and lets later attempts through.
func failWatchOnce(clientset *fake.Clientset, resource string) {
	// The fake clientset serialises reactors, so hasFailed needs no lock.
	hasFailed := false
	clientset.PrependWatchReactor(resource, func(k8stesting.Action) (bool, watch.Interface, error) {
		if hasFailed {
			return false, nil, nil
		}
		hasFailed = true
		return true, nil, errors.New("watch interrupted")
	})
}

func TestManagerShutdownWaitsForInformersToStop(t *testing.T) {
	t.Parallel()

	// The bubble fails the test if any informer goroutine is still running when it ends.
	synctest.Test(t, func(t *testing.T) {
		manager := newManager(t, fake.NewClientset(newPod("api")), discardLogger())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		manager.Start(ctx)
		waitForSync(t, manager)

		stopped := make(chan struct{})
		go func() {
			_ = manager.Shutdown(context.Background())
			close(stopped)
		}()
		synctest.Wait()
		select {
		case <-stopped:
			t.Error("expected Shutdown to wait while informers are running")
		default:
		}

		cancel()
		synctest.Wait()
		select {
		case <-stopped:
		default:
			t.Error("expected Shutdown to return once the context is cancelled")
		}
	})
}

func TestManagerShutdownWithoutStartReturns(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		if err := newManager(t, fake.NewClientset(), discardLogger()).Shutdown(context.Background()); err != nil {
			t.Fatalf("expected nil error for unstarted manager, got %v", err)
		}
	})
}

func TestManagerShutdownReturnsContextErrorWhenCancelled(t *testing.T) {
	t.Parallel()

	clientset := fake.NewClientset()
	block := make(chan struct{})
	clientset.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		<-block
		return true, &corev1.PodList{}, nil
	})

	manager := newManager(t, clientset, discardLogger())
	runCtx, cancelRun := context.WithCancel(context.Background())
	manager.Start(runCtx)
	t.Cleanup(func() {
		close(block)
		cancelRun()
		_ = manager.Shutdown(context.Background())
	})

	shutdownCtx, cancelShutdown := context.WithCancel(context.Background())
	cancelShutdown()

	if err := manager.Shutdown(shutdownCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from Shutdown, got %v", err)
	}
}
