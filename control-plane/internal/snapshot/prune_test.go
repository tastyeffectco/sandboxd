package snapshot

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/idlock"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	return &Manager{
		SnapshotsRoot: t.TempDir(),
		RetentionDays: 7,
		Locks:         idlock.New(),
		Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// put writes one snapshot (and its sidecar) taken daysAgo days ago.
func put(t *testing.T, m *Manager, id string, daysAgo int, meta *Meta) string {
	t.Helper()
	ts := time.Now().UTC().AddDate(0, 0, -daysAgo).Format(tsLayout)
	if err := os.MkdirAll(m.dir(id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.zstPath(id, ts), []byte("zstd"), 0o644); err != nil {
		t.Fatal(err)
	}
	if meta != nil {
		b, _ := json.Marshal(meta)
		if err := os.WriteFile(m.metaPath(id, ts), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return ts
}

func timestamps(t *testing.T, m *Manager, id string) []string {
	t.Helper()
	ts, err := m.listTimestamps(id)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func TestListIsNewestFirstWithSidecarDetails(t *testing.T) {
	m := testManager(t)
	old := put(t, m, "sb", 3, nil)
	recent := put(t, m, "sb", 1, &Meta{SizeBytes: 1 << 20, Auto: true})
	list, err := m.List("sb")
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v err %v", list, err)
	}
	if list[0].TS != recent || list[1].TS != old {
		t.Fatalf("order %q, %q: want newest first", list[0].TS, list[1].TS)
	}
	if list[0].SizeBytes != 1<<20 || !list[0].Auto || list[0].CompressedSizeBytes != 4 {
		t.Fatalf("details %+v", list[0])
	}
}

func TestListOfAnUnknownSandboxIsEmpty(t *testing.T) {
	list, err := testManager(t).List("never-snapshotted")
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("list %#v err %v: want an empty, non-nil list", list, err)
	}
}

func TestPruneDeletesOnlySnapshotsPastRetention(t *testing.T) {
	m := testManager(t)
	newest := put(t, m, "sb", 0, &Meta{})
	inWindow := put(t, m, "sb", 3, &Meta{})
	old := put(t, m, "sb", 10, &Meta{})
	if err := m.Prune("sb"); err != nil {
		t.Fatal(err)
	}
	got := timestamps(t, m, "sb")
	if len(got) != 2 || got[0] != newest || got[1] != inWindow {
		t.Fatalf("kept %q, want %q and %q", got, newest, inWindow)
	}
	if _, err := os.Stat(m.metaPath("sb", old)); !os.IsNotExist(err) {
		t.Fatal("the pruned snapshot's sidecar was left behind")
	}
}

func TestPruneAlwaysKeepsTheNewestSnapshot(t *testing.T) {
	m := testManager(t)
	newest := put(t, m, "sb", 30, nil)
	put(t, m, "sb", 40, nil)
	put(t, m, "sb", 50, nil)
	if err := m.Prune("sb"); err != nil {
		t.Fatal(err)
	}
	if got := timestamps(t, m, "sb"); len(got) != 1 || got[0] != newest {
		t.Fatalf("kept %q, want only the newest %q even though it is past retention", got, newest)
	}
}

func TestPruneLeavesFilesItCannotRead(t *testing.T) {
	m := testManager(t)
	put(t, m, "sb", 0, nil)
	odd := filepath.Join(m.dir("sb"), "not-a-timestamp.img.zst")
	if err := os.WriteFile(odd, []byte("?"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Prune("sb"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(odd); err != nil {
		t.Fatal("an unparseable snapshot name was deleted")
	}
}

func TestPruneDefaultsToSevenDays(t *testing.T) {
	m := testManager(t)
	m.RetentionDays = 0
	put(t, m, "sb", 0, nil)
	six := put(t, m, "sb", 6, nil)
	put(t, m, "sb", 8, nil)
	if err := m.Prune("sb"); err != nil {
		t.Fatal(err)
	}
	if got := timestamps(t, m, "sb"); len(got) != 2 || got[1] != six {
		t.Fatalf("kept %q: want the 0- and 6-day-old snapshots", got)
	}
}
