package instancecfg

import (
	"testing"
	"time"
)

func TestLiveReadsWhatWasSet(t *testing.T) {
	l := New(Snapshot{IdleEnabled: true, IdleThresholdSeconds: 2100, KeepaliveMaxSeconds: 86400, TimeZone: "Europe/Paris",
		DefaultModels: map[string]string{"opencode": "free"}})
	if !l.IdleEnabled() || l.IdleThreshold() != 35*time.Minute || l.KeepaliveMax() != 24*time.Hour {
		t.Fatalf("lifecycle: enabled=%v threshold=%v keepalive=%v", l.IdleEnabled(), l.IdleThreshold(), l.KeepaliveMax())
	}
	if l.TimeZone() != "Europe/Paris" || l.DefaultModel("opencode") != "free" || l.DefaultModel("codex") != "" {
		t.Fatalf("zone=%q opencode=%q codex=%q", l.TimeZone(), l.DefaultModel("opencode"), l.DefaultModel("codex"))
	}
	l.Set(Snapshot{IdleEnabled: false, IdleThresholdSeconds: 60})
	if l.IdleEnabled() || l.IdleThreshold() != time.Minute || l.TimeZone() != "" || l.DefaultModel("opencode") != "" {
		t.Fatalf("after Set: %+v", l.Snapshot())
	}
}

func TestStoredModelsNeverShareTheCallersMap(t *testing.T) {
	models := map[string]string{"opencode": "a"}
	l := New(Snapshot{DefaultModels: models})
	models["opencode"] = "changed by caller"
	if got := l.DefaultModel("opencode"); got != "a" {
		t.Fatalf("New kept the caller's map: %q", got)
	}
	next := map[string]string{"codex": "b"}
	l.Set(Snapshot{DefaultModels: next})
	next["codex"] = "changed by caller"
	if got := l.DefaultModel("codex"); got != "b" {
		t.Fatalf("Set kept the caller's map: %q", got)
	}
}

func TestNilModelsBecomeAnEmptyMap(t *testing.T) {
	if m := New(Snapshot{}).Snapshot().DefaultModels; m == nil || len(m) != 0 {
		t.Fatalf("want an empty, non-nil map, got %#v", m)
	}
}
