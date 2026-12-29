package engine

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records/memory"
)

// A front end may bring several stacks up at once: they share the limit of the engine.
func TestParallelInstallersOfSeveralStacks(t *testing.T) {
	world := newFakeWorld(t)
	if err := WithParallelism(1)(world.engine); err != nil {
		t.Fatal(err)
	}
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
			Manifest: decodeManifest(t, manifestWithoutAPI),
			Records:  memory.New(nil),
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

func TestWithParallelismLimitsImageLoads(t *testing.T) {
	tests := []struct {
		name                 string
		parallelism          int
		expectedRunningCount int
	}{
		{
			name:                 "one at once",
			parallelism:          1,
			expectedRunningCount: 1,
		},
		{
			name:                 "two at once",
			parallelism:          2,
			expectedRunningCount: 2,
		},
		{
			name:                 "more than the images",
			parallelism:          DefaultParallelism,
			expectedRunningCount: 3,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world, layouts, shop := newWorldWithLayouts(t)
			if err := WithParallelism(tc.parallelism)(world.engine); err != nil {
				t.Fatal(err)
			}
			var runningCount, maxRunningCount atomic.Int64
			events := event.SinkFunc(func(emitted event.Event) {
				if emitted.Kind != event.Step || emitted.Action != event.Action(plan.ActionLoad) || emitted.Total > 0 {
					return
				}
				if emitted.Status == event.Working {
					maxRunningCount.Store(max(maxRunningCount.Load(), runningCount.Add(1)))
				} else {
					runningCount.Add(-1)
				}
			})
			// The first load waits for the others that may run with it.
			var firstLoad sync.Once
			layouts.onOpenBlob = func() {
				firstLoad.Do(func() {
					deadline := time.Now().Add(5 * time.Second)
					for maxRunningCount.Load() < int64(tc.expectedRunningCount) && time.Now().Before(deadline) {
						time.Sleep(time.Millisecond)
					}
				})
			}

			if _, err := world.engine.Up(t.Context(), shop, UpOptions{Events: events}); err != nil {
				t.Fatal(err)
			}
			if got := maxRunningCount.Load(); got != int64(tc.expectedRunningCount) {
				t.Errorf("expected %d images sent at once, got %d", tc.expectedRunningCount, got)
			}
		})
	}
}

func TestWithParallelismInvalid(t *testing.T) {
	for _, parallelism := range []int{0, -1} {
		err := WithParallelism(parallelism)(newFakeWorld(t).engine)
		if !errors.Is(err, errdefs.ErrInvalid) {
			t.Errorf("parallelism %d: expected ErrInvalid, got %v", parallelism, err)
		}
	}
}
