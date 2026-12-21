package events

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"
)

type row struct{ id, owner, app, sandbox, task, snapshot, typ, severity, message, payload, createdAt string }

type fakeStore struct {
	mu   sync.Mutex
	rows []row
	err  error
	// the write context's error at the moment of the write
	ctxErr error
}

func (f *fakeStore) InsertAppEvent(ctx context.Context, id, ownerToken, appID, sandboxID, taskID, snapshotID, typ, severity, message, payloadJSON, createdAt string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ctxErr = ctx.Err()
	f.rows = append(f.rows, row{id, ownerToken, appID, sandboxID, taskID, snapshotID, typ, severity, message, payloadJSON, createdAt})
	return f.err
}

func TestRecordWritesOneRow(t *testing.T) {
	s := &fakeStore{}
	New(s, nil).Record(context.Background(), Event{OwnerToken: "o", AppID: "a", SandboxID: "s", Type: TaskCompleted,
		Message: "done", Payload: map[string]any{"task": "t1"}})
	if len(s.rows) != 1 {
		t.Fatalf("rows = %d", len(s.rows))
	}
	r := s.rows[0]
	if r.owner != "o" || r.app != "a" || r.sandbox != "s" || r.typ != TaskCompleted || r.message != "done" {
		t.Fatalf("row %+v", r)
	}
	if r.severity != SeverityInfo {
		t.Errorf("default severity = %q, want info", r.severity)
	}
	if r.payload != `{"task":"t1"}` {
		t.Errorf("payload = %q", r.payload)
	}
	if _, err := time.Parse(time.RFC3339, r.createdAt); err != nil {
		t.Errorf("created_at %q is not RFC3339: %v", r.createdAt, err)
	}
	if len(r.id) != 26 {
		t.Errorf("id %q is not a ULID", r.id)
	}
}

func TestRecordKeepsTheEventWhenThePayloadCannotBeEncoded(t *testing.T) {
	s := &fakeStore{}
	New(s, nil).Record(context.Background(), Event{OwnerToken: "o", Type: AppUpdated, Severity: SeverityWarning,
		Payload: map[string]any{"bad": make(chan int)}})
	if len(s.rows) != 1 || s.rows[0].payload != "" || s.rows[0].severity != SeverityWarning {
		t.Fatalf("rows %+v", s.rows)
	}
}

func TestRecordWritesEvenWhenTheRequestWasCancelled(t *testing.T) {
	s := &fakeStore{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	New(s, nil).Record(ctx, Event{OwnerToken: "o", Type: AppDeleted})
	if len(s.rows) != 1 || s.ctxErr != nil {
		t.Fatalf("the write used the cancelled request context (rows %d, err %v)", len(s.rows), s.ctxErr)
	}
}

func TestRecordIsBestEffortAndNilSafe(t *testing.T) {
	New(&fakeStore{err: errors.New("disk full")}, nil).Record(context.Background(), Event{Type: AppCreated})
	New(nil, nil).Record(context.Background(), Event{Type: AppCreated})
	var r *Recorder
	r.Record(context.Background(), Event{Type: AppCreated})
}

func TestIDsSortInEmissionOrder(t *testing.T) {
	s := &fakeStore{}
	rec := New(s, nil)
	for i := 0; i < 200; i++ {
		rec.Record(context.Background(), Event{OwnerToken: "o", Type: TaskStarted})
	}
	ids := make([]string, len(s.rows))
	for i, r := range s.rows {
		ids[i] = r.id
	}
	if !sort.StringsAreSorted(ids) {
		t.Fatal("ids emitted in the same millisecond do not sort in emission order")
	}
}
