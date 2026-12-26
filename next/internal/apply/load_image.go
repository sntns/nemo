package apply

import (
	"context"
	"fmt"
	"time"

	"github.com/sntns/nemo/next/internal/images"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// loadProgressInterval is the time between two events of the progress of a load.
const loadProgressInterval = 5 * time.Second

// loadImage sends an image to the target, from where the bundles have it. It returns
// true if the target has the image now: another command may have loaded it.
func (e *planExecution) loadImage(ctx context.Context, node plan.Node) (bool, error) {
	imageSources := images.ListImageSources(node.Name, e.manifestBundles.Bundles, e.installedBundles.Bundles)
	lastEventTime := time.Now()
	reportProgress := func(sentBytes, totalBytes int64) {
		if time.Since(lastEventTime) < loadProgressInterval {
			return
		}
		lastEventTime = time.Now()
		e.Events.Emit(event.Event{
			Kind:    event.Step,
			NodeID:  node.ID,
			Action:  event.Action(node.Action),
			Status:  event.Working,
			Text:    fmt.Sprintf("%d of %d MB", sentBytes>>20, totalBytes>>20),
			Current: sentBytes,
			Total:   totalBytes,
		})
	}
	return e.ImageLoader.LoadImage(ctx, node.Name, imageSources, reportProgress)
}
