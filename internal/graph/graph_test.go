package graph_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/sntns/nemo/internal/graph"
)

func TestWalkRunsDependenciesFirst(t *testing.T) {
	nodes := []graph.Node{
		{ID: "network"},
		{ID: "database", DependsOn: []string{"network"}},
		{ID: "api", DependsOn: []string{"database", "network"}},
		{ID: "web", DependsOn: []string{"api"}},
	}
	var mu sync.Mutex
	var startedNodes []string
	results, err := graph.Walk(t.Context(), nodes, nil, nil, func(_ context.Context, id string) error {
		mu.Lock()
		defer mu.Unlock()
		startedNodes = append(startedNodes, id)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	expectedNodes := []string{"network", "database", "api", "web"}
	if !slices.Equal(startedNodes, expectedNodes) {
		t.Fatalf("expected the nodes to start as %v, got %v", expectedNodes, startedNodes)
	}
	for id, result := range results {
		if result.State != graph.Done {
			t.Fatalf("expected %s to be done, got %v", id, result.State)
		}
	}
}

// Many images are loaded while the installers run: the first installer starts as soon as its
// own images are there.
func TestWalkWithALimitedGroup(t *testing.T) {
	nodes := []graph.Node{
		{ID: "image of database", Group: "images"},
		{ID: "image of cache", Group: "images"},
		{ID: "image of api", Group: "images"},
		{ID: "api", DependsOn: []string{"database", "image of api"}},
		{ID: "database", DependsOn: []string{"image of database"}},
		{ID: "cache", DependsOn: []string{"image of cache"}},
	}
	var mu sync.Mutex
	var startedImages []string
	runningImages := 0
	databaseStarted := make(chan struct{})
	_, err := graph.Walk(t.Context(), nodes, map[string]int{"images": 1}, nil, func(ctx context.Context, id string) error {
		if id == "database" {
			close(databaseStarted)
		}
		if !strings.HasPrefix(id, "image of ") {
			return nil
		}
		mu.Lock()
		startedImages = append(startedImages, id)
		runningImages++
		if runningImages > 1 {
			t.Errorf("expected one image at once, got %d", runningImages)
		}
		mu.Unlock()
		if id == "image of api" {
			<-databaseStarted
		}
		mu.Lock()
		runningImages--
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	expectedImages := []string{"image of database", "image of cache", "image of api"}
	if !slices.Equal(startedImages, expectedImages) {
		t.Errorf("expected the images to start in the order given, %v, got %v", expectedImages, startedImages)
	}
}

func TestWalkWhenANodeFails(t *testing.T) {
	apiError := errors.New("api failed")
	nodes := []graph.Node{
		{ID: "api"},
		{ID: "web", DependsOn: []string{"api"}},
		{ID: "report", DependsOn: []string{"web"}},
		{ID: "database"},
		{ID: "cache", DependsOn: []string{"database"}},
	}
	results, err := graph.Walk(t.Context(), nodes, nil, nil, func(_ context.Context, id string) error {
		if id == "api" {
			return apiError
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	expectedResults := map[string]graph.Result{
		"api":      {State: graph.Failed, Err: apiError},
		"web":      {State: graph.NotRun, BlockedBy: "api"},
		"report":   {State: graph.NotRun, BlockedBy: "api"},
		"database": {State: graph.Done},
		"cache":    {State: graph.Done},
	}
	for id, expectedResult := range expectedResults {
		if results[id] != expectedResult {
			t.Errorf("%s: expected %+v, got %+v", id, expectedResult, results[id])
		}
	}
}

func TestWalkWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	nodes := []graph.Node{
		{ID: "recreate"},
		{ID: "upgrade", DependsOn: []string{"recreate"}},
		{ID: "report", DependsOn: []string{"upgrade"}},
	}
	results, err := graph.Walk(ctx, nodes, nil, nil, func(ctx context.Context, _ string) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"recreate", "upgrade", "report"} {
		if results[id].State != graph.Canceled || !errors.Is(results[id].Err, context.Canceled) {
			t.Errorf("expected %s to be canceled, got %+v", id, results[id])
		}
	}
}

// After a ^C too, an installer that failed on its own is Failed, not Canceled.
func TestWalkWhenANodeFailsAfterACancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	apiError := errors.New("no space left on device")
	results, err := graph.Walk(ctx, []graph.Node{{ID: "api"}}, nil, nil, func(context.Context, string) error {
		cancel()
		return apiError
	})
	if err != nil {
		t.Fatal(err)
	}
	if results["api"] != (graph.Result{State: graph.Failed, Err: apiError}) {
		t.Fatalf("expected api to fail with its error, got %+v", results["api"])
	}
}

func TestWalkRefusesAnInvalidGraph(t *testing.T) {
	for name, test := range map[string]struct {
		nodes         []graph.Node
		expectedError string
	}{
		"a cycle": {
			nodes: []graph.Node{
				{ID: "a", DependsOn: []string{"b"}},
				{ID: "b", DependsOn: []string{"a"}},
			},
			expectedError: "dependency cycle: ",
		},
		"an unknown dependency": {
			nodes: []graph.Node{
				{ID: "a", DependsOn: []string{"ghost"}},
			},
			expectedError: "which does not exist",
		},
		"two nodes of one name": {
			nodes: []graph.Node{
				{ID: "a"},
				{ID: "a"},
			},
			expectedError: "declared twice",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := graph.Walk(t.Context(), test.nodes, nil, nil, func(context.Context, string) error {
				t.Error("expected no node to run")
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), test.expectedError) {
				t.Errorf("Walk: expected the error %q, got %v", test.expectedError, err)
			}
			_, err = graph.ComputeDepths(test.nodes)
			if err == nil || !strings.Contains(err.Error(), test.expectedError) {
				t.Errorf("ComputeDepths: expected the error %q, got %v", test.expectedError, err)
			}
		})
	}
}
