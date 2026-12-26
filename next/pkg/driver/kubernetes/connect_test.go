package kubernetes_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
)

// A cluster that does not answer is asked again. A kubeconfig that cannot be read
// is not a cluster that does not answer.
func TestInvalidKubeconfig(t *testing.T) {
	kubeconfigPath := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(kubeconfigPath, []byte("not a kubeconfig"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", kubeconfigPath)
	kubernetesDriver, err := kubernetes.New(plugin.Config{
		Settings: plugin.Settings{
			Place: "installer.kubernetes",
			JSON:  []byte(defaultSettings),
		},
		Events: event.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}

	for name, call := range map[string]func(context.Context) error{
		"wait": func(ctx context.Context) error {
			_, err := kubernetesDriver.Wait(ctx, driver.RunReference{}, nil)
			return err
		},
		"stop": func(ctx context.Context) error {
			_, err := kubernetesDriver.Stop(ctx, driver.RunReference{})
			return err
		},
		"remove": func(ctx context.Context) error {
			return kubernetesDriver.Remove(ctx, driver.RunReference{})
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			err := call(ctx)
			if ctx.Err() != nil {
				t.Fatal("expected Start to stop asking before the end of the context")
			}
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Errorf("expected an invalid kubeconfig, got %v", err)
			}
		})
	}
}
