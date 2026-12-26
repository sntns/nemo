package engine

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// The label of a network says that it is the stack's, even if the records do not have it:
// nemo was killed, or the records were lost.
func TestUpAndDownWithANetworkThatTheRecordsDoNotHave(t *testing.T) {
	t.Run("network of the manifest", func(t *testing.T) {
		// Given an installed stack whose records are lost
		world := newFakeWorld(t)
		stackWithLostRecords := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
		if _, err := world.engine.Up(t.Context(), stackWithLostRecords, UpOptions{}); err != nil {
			t.Fatal(err)
		}
		callsBefore := world.target.Calls()

		// When the stack goes up, then the network stays as it is
		shop := Stack{Manifest: decodeManifest(t, shopManifest)}
		if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
			t.Fatal(err)
		}
		if calls := world.target.Calls(); !slices.Equal(calls, callsBefore) {
			t.Errorf("expected the up to keep the network, got the calls %v", calls[len(callsBefore):])
		}

		// When the stack goes down, then the network is removed
		if _, err := world.engine.Down(t.Context(), shop, DownOptions{}); err != nil {
			t.Fatal(err)
		}
		if world.target.HasNetwork("shop_default") {
			t.Errorf("expected the down to remove the network, got the calls %v", world.target.Calls())
		}
	})

	t.Run("network with another configuration", func(t *testing.T) {
		world := newFakeWorld(t)
		world.target.AddNetwork("shop", target.Network{Name: "shop_default", Hash: "sha256:former"})
		shop := Stack{Manifest: decodeManifest(t, shopManifest)}

		if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
			t.Fatal(err)
		}
		if calls := world.target.Calls(); !slices.Equal(calls, []string{"recreate network/shop_default"}) {
			t.Errorf("expected the up to recreate the network, got the calls %v", calls)
		}

		if _, err := world.engine.Down(t.Context(), shop, DownOptions{}); err != nil {
			t.Fatal(err)
		}
		if world.target.HasNetwork("shop_default") {
			t.Errorf("expected the down to remove the network, got the calls %v", world.target.Calls())
		}
	})
}
