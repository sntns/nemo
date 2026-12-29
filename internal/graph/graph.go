// Package graph runs nodes, each one once the nodes that it depends on are done.
// The nodes that do not depend on a failed one go on, as in Terraform's walker.
package graph

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// State is how a node ended.
type State string

const (
	Done   State = "done"
	Failed State = "failed"
	// NotRun is a node that did not run because a node before it failed.
	NotRun State = "not run"
	// Canceled is a node that was stopped, or did not start, because the context ended.
	Canceled State = "canceled"
)

// Node is what Walk runs once.
type Node struct {
	ID        string
	DependsOn []string
	// Group is what Walk limits together. It is empty for a node without a limit.
	Group string
}

// Result is how a node ended, and why.
type Result struct {
	State State
	Err   error
	// BlockedBy is the failed node because of which a node is NotRun.
	BlockedBy string
}

// Walk calls runNode for each node, in parallel, and returns the result of each. It runs at
// most maxRunningByGroup nodes of a group at once, and starts them in the order of nodes.
// If onNodeEnded is given, it is called at each end, from the goroutine that
// called Walk. No node starts once ctx is done. The error is that of a graph
// that cannot run.
func Walk(ctx context.Context, nodes []Node, maxRunningByGroup map[string]int, onNodeEnded func(id string, result Result), runNode func(ctx context.Context, id string) error) (map[string]Result, error) {
	depths, err := ComputeDepths(nodes)
	if err != nil {
		return nil, err
	}
	// With the dependencies first, one pass is enough to see that a node is
	// blocked, and all those that depend on it.
	waitingNodes := slices.SortedStableFunc(slices.Values(nodes), func(a, b Node) int {
		return cmp.Compare(depths[a.ID], depths[b.ID])
	})

	results := map[string]Result{}
	recordResult := func(id string, result Result) {
		results[id] = result
		if onNodeEnded != nil {
			onNodeEnded(id, result)
		}
	}

	type finishedNode struct {
		id    string
		group string
		err   error
	}
	finishedNodes := make(chan finishedNode)
	runningCount := 0
	runningCountByGroup := map[string]int{}
	for {
		var stillWaitingNodes []Node
		for _, node := range waitingNodes {
			isReady := true
			isBlocked := false
			for _, dependencyID := range node.DependsOn {
				dependencyResult, isFinished := results[dependencyID]
				if !isFinished {
					isReady = false
					continue
				}
				if dependencyResult.State == Done {
					continue
				}
				isBlocked = true
				if dependencyResult.State == Failed {
					recordResult(node.ID, Result{State: NotRun, BlockedBy: dependencyID})
				} else {
					// The node ends like its dependency: not run, or canceled.
					recordResult(node.ID, dependencyResult)
				}
				break
			}
			if isBlocked {
				continue
			}
			if !isReady {
				stillWaitingNodes = append(stillWaitingNodes, node)
				continue
			}
			if ctx.Err() != nil {
				recordResult(node.ID, Result{State: Canceled, Err: ctx.Err()})
				continue
			}
			maxRunning, isLimited := maxRunningByGroup[node.Group]
			if isLimited && runningCountByGroup[node.Group] >= maxRunning {
				stillWaitingNodes = append(stillWaitingNodes, node)
				continue
			}
			runningCount++
			runningCountByGroup[node.Group]++
			go func() {
				err := runNode(ctx, node.ID)
				finishedNodes <- finishedNode{id: node.ID, group: node.Group, err: err}
			}()
		}
		waitingNodes = stillWaitingNodes

		if runningCount == 0 {
			return results, nil
		}
		finished := <-finishedNodes
		runningCount--
		runningCountByGroup[finished.group]--
		// A node may fail on its own after the cancellation.
		isCanceled := ctx.Err() != nil && errors.Is(finished.err, ctx.Err())
		switch {
		case isCanceled:
			recordResult(finished.id, Result{State: Canceled, Err: finished.err})
		case finished.err != nil:
			recordResult(finished.id, Result{State: Failed, Err: finished.err})
		default:
			recordResult(finished.id, Result{State: Done})
		}
	}
}

// ComputeDepths returns the length of the longest chain of dependencies before
// each node. The error is a node given twice, an unknown dependency, or a cycle.
func ComputeDepths(nodes []Node) (map[string]int, error) {
	dependencies := map[string][]string{}
	for _, node := range nodes {
		if _, ok := dependencies[node.ID]; ok {
			return nil, fmt.Errorf("node %s is declared twice", node.ID)
		}
		dependencies[node.ID] = node.DependsOn
	}

	depths := map[string]int{}
	for _, node := range nodes {
		if err := computeDepth(node.ID, nil, dependencies, depths); err != nil {
			return nil, err
		}
	}
	return depths, nil
}

// computeDepth writes in depths the depth of a node and of all its dependencies.
// path is the chain of the nodes that led to this one.
func computeDepth(nodeID string, path []string, dependencies map[string][]string, depths map[string]int) error {
	cycleStart := slices.Index(path, nodeID)
	if cycleStart >= 0 {
		cycle := append(path[cycleStart:], nodeID)
		return fmt.Errorf("dependency cycle: %s", strings.Join(cycle, " -> "))
	}
	if _, ok := depths[nodeID]; ok {
		return nil
	}

	depth := 0
	for _, dependencyID := range dependencies[nodeID] {
		if _, ok := dependencies[dependencyID]; !ok {
			return fmt.Errorf("node %s depends on %s, which does not exist", nodeID, dependencyID)
		}
		if err := computeDepth(dependencyID, append(path, nodeID), dependencies, depths); err != nil {
			return err
		}
		depth = max(depth, depths[dependencyID]+1)
	}
	depths[nodeID] = depth
	return nil
}
