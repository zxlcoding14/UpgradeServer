package upgrade

import "testing"

func TestRolloutDeterministic(t *testing.T) {
	for i := 0; i < 200; i++ {
		a := RolloutAllows("device-abc", "1.0.0.0", 50)
		b := RolloutAllows("device-abc", "1.0.0.0", 50)
		if a != b {
			t.Fatalf("rollout not deterministic on iteration %d: %v vs %v", i, a, b)
		}
	}
}

func TestRolloutBounds(t *testing.T) {
	if !RolloutAllows("", "1.0.0.0", 100) {
		t.Error("pct=100 must allow even an anonymous device")
	}
	if RolloutAllows("x", "1.0.0.0", 0) {
		t.Error("pct=0 must never allow")
	}
	if RolloutAllows("", "1.0.0.0", 50) {
		t.Error("anonymous device must fail closed under partial rollout")
	}
}

func TestResolvePicksNewestActive(t *testing.T) {
	rels := []Release{
		{Version: "1.0.0.0", Strategy: StrategyPrompt, Active: true, Rollout: 100, URL: "u1"},
		{Version: "2.0.0.0", Strategy: StrategyForce, Active: true, Rollout: 100, URL: "u2"},
		{Version: "3.0.0.0", Strategy: StrategySilent, Active: false, Rollout: 100, URL: "u3"},
	}
	got, ok := Resolve(rels, "1.0.0.0", "dev")
	if !ok || got.Version != "2.0.0.0" {
		t.Fatalf("Resolve = %+v ok=%v, want 2.0.0.0", got, ok)
	}
}

func TestResolveNoUpdate(t *testing.T) {
	rels := []Release{{Version: "2.0.0.0", Strategy: StrategyPrompt, Active: true, Rollout: 100, URL: "u"}}
	if _, ok := Resolve(rels, "2.0.0.0", "dev"); ok {
		t.Error("must not return an update when current >= newest")
	}
	if _, ok := Resolve(rels, "3.0.0.0", "dev"); ok {
		t.Error("must not return an update when current is already newer")
	}
	if _, ok := Resolve(nil, "1.0.0.0", "dev"); ok {
		t.Error("must not return an update from an empty catalog")
	}
}
