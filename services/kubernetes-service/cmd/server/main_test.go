package main

import (
	"log/slog"
	"reflect"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/watchers"
)

func TestBuildHandlersWiresEveryRouterHandler(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatalf("load default config: %v", err)
	}

	logger := slog.New(slog.DiscardHandler)
	clientset := fake.NewClientset()
	k8sClient := kubernetes.NewClient(clientset, time.Second)
	watcherManager, err := watchers.NewManager(clientset, 0, logger)
	if err != nil {
		t.Fatalf("initialize watcher manager: %v", err)
	}

	handlers := buildHandlers(cfg, logger, k8sClient, watcherManager)
	v := reflect.ValueOf(handlers)
	typ := v.Type()

	for i := range v.NumField() {
		field := v.Field(i)
		if field.Kind() == reflect.Pointer && field.IsNil() {
			t.Errorf("api.Handlers.%s is nil; wire it in buildHandlers", typ.Field(i).Name)
		}
	}
}
