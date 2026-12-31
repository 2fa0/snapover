package main

import (
	"testing"

	"github.com/2fa0/snapover/internal/discovery"
	"github.com/2fa0/snapover/internal/settings"
	clipsync "github.com/2fa0/snapover/internal/sync"
)

func TestDiscoveryVisibilityFiltersAndHidesName(t *testing.T) {
	a := interfaceTestApp(t)
	a.devices = []clipsync.Device{{ID: "paired-id"}}
	a.discovered = []discovery.Device{{ID: "paired-id"}, {ID: "stranger-id"}}
	a.setDiscoveryVisibility(settings.DiscoveryVisibilityPaired)
	if len(a.discovered) != 1 || a.discovered[0].ID != "paired-id" {
		t.Fatal("visibility change left stale devices")
	}
	if a.cfg.Values.DiscoveryVisibility != settings.DiscoveryVisibilityPaired {
		t.Fatal("visibility not saved")
	}
	scope := a.currentDiscoveryScope()
	a.applyDiscovery(discovery.Snapshot{
		Scope: &scope,
		Devices: []discovery.Device{
			{ID: "paired-id", Name: "known"},
			{ID: "stranger-id", Name: "unknown"},
		},
	})
	if len(a.discovered) != 1 || a.discovered[0].ID != "paired-id" {
		t.Fatalf("paired-only leaked stranger: %+v", a.discovered)
	}

	a.setDiscoveryVisibility(settings.DiscoveryVisibilityOff)
	if len(a.discovered) != 0 {
		t.Fatal("off mode left stale devices")
	}
	a.applyDiscovery(discovery.Snapshot{
		Scope:   &scope,
		Devices: []discovery.Device{{ID: "paired-id", Name: "known"}},
	})
	if len(a.discovered) != 0 {
		t.Fatalf("off mode should clear discovered devices: %+v", a.discovered)
	}

	a.setDiscoveryVisibility(settings.DiscoveryVisibilityAll)
	a.setHideBroadcastName(true)
	if !a.currentDiscoveryPolicy().HideName || !a.cfg.Values.HideBroadcastName {
		t.Fatal("hide broadcast name not saved or applied to policy")
	}
}
