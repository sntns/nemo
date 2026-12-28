package daemon

import (
	"context"
	"fmt"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

const swarmPort = "2377"

// InitSwarm makes the Docker the manager of a new Swarm.
func (daemon *Daemon) InitSwarm(ctx context.Context) error {
	_, err := daemon.Client.SwarmInit(ctx, client.SwarmInitOptions{
		ListenAddr:    "0.0.0.0:" + swarmPort,
		AdvertiseAddr: daemon.address,
	})
	if err != nil {
		return fmt.Errorf("creating a Swarm: %w", err)
	}
	return nil
}

// JoinSwarm makes the Docker a worker of the Swarm of a manager, and waits until the manager
// can give it tasks.
func (daemon *Daemon) JoinSwarm(ctx context.Context, manager *Daemon) error {
	inspected, err := manager.Client.SwarmInspect(ctx, client.SwarmInspectOptions{})
	if err != nil {
		return err
	}
	_, err = daemon.Client.SwarmJoin(ctx, client.SwarmJoinOptions{
		ListenAddr:    "0.0.0.0:" + swarmPort,
		AdvertiseAddr: daemon.address,
		RemoteAddrs:   []string{manager.address + ":" + swarmPort},
		JoinToken:     inspected.Swarm.JoinTokens.Worker,
	})
	if err != nil {
		return fmt.Errorf("joining the Swarm: %w", err)
	}

	info, err := daemon.Client.Info(ctx, client.InfoOptions{})
	if err != nil {
		return err
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		node, err := manager.Client.NodeInspect(ctx, info.Info.Swarm.NodeID, client.NodeInspectOptions{})
		if err != nil {
			return err
		}
		if node.Node.Status.State == swarm.NodeStateReady {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the node is %s after 30 seconds, not ready", node.Node.Status.State)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
