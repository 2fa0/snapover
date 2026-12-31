package discovery

import (
	"slices"
	"testing"
)

func TestDiscoveryPolicyAndHiddenName(t *testing.T) {
	local := Device{ID: "0123456789abcdef0123456789abcdef", Name: "secret-laptop", Platform: "macos"}

	visible := discoveryTXT(local, false)
	if !slices.Contains(visible, "name=secret-laptop") {
		t.Fatalf("expected visible name in TXT: %v", visible)
	}

	hidden := discoveryTXT(local, true)
	if !slices.Contains(hidden, "name=") {
		t.Fatalf("expected empty name in TXT when hidden: %v", hidden)
	}
	if slices.Contains(hidden, "name=secret-laptop") {
		t.Fatalf("real name leaked in TXT: %v", hidden)
	}
	if !slices.Contains(hidden, "id="+local.ID) || !slices.Contains(hidden, "platform=macos") {
		t.Fatalf("id/platform missing from TXT: %v", hidden)
	}

	if !(Policy{}).shouldAdvertise() {
		t.Fatal("default policy should advertise")
	}
	if (Policy{PairedOnly: true}).shouldAdvertise() {
		t.Fatal("paired-only policy should not advertise when not pairing")
	}
	if !(Policy{PairedOnly: true, Pairing: true}).shouldAdvertise() {
		t.Fatal("paired-only policy should advertise while pairing")
	}
	if (Policy{Off: true, Pairing: true}).shouldAdvertise() {
		t.Fatal("off policy must not advertise")
	}
}
