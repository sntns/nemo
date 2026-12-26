package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// A front end may bring several stacks up at once: they share the limit of the engine.
func TestParallelInstallersOfSeveralStacks(t *testing.T) {
	world := newFakeWorld(t)
	world.engine.slots = make(chan struct{}, 1)
	var runningCount, maxRunningCount atomic.Int64
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		countAtStart := runningCount.Add(1)
		defer runningCount.Add(-1)
		time.Sleep(20 * time.Millisecond)
		maxRunningCount.Store(max(maxRunningCount.Load(), countAtStart, runningCount.Load()))
		return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	})

	var ups sync.WaitGroup
	for _, stackName := range []string{"shop", "blog", "shed"} {
		stack := Stack{
			Manifest:       decodeManifest(t, manifestWithoutAPI),
			RecordsBackend: memory.New(nil),
		}
		stack.Manifest.Name = stackName
		ups.Go(func() {
			_, err := world.engine.Up(t.Context(), stack, UpOptions{})
			if err != nil {
				t.Error(err)
			}
		})
	}
	ups.Wait()

	if got := maxRunningCount.Load(); got != 1 {
		t.Errorf("expected one installer at once, got %d", got)
	}
}
