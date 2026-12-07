package audit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type row struct {
	at                                               int64
	kind, name, ip, external, action, target, detail string
	ctxErr                                           error
}

type fakeStore struct {
	mu   sync.Mutex
	rows []row
	err  error
}

func (f *fakeStore) InsertAudit(ctx context.Context, at int64, actorKind, actorName, actorIP, externalUserID, action, target, detail string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = append(f.rows, row{at, actorKind, actorName, actorIP, externalUserID, action, target, detail, ctx.Err()})
	return f.err
}

func TestWriteRecordsOneRow(t *testing.T) {
	s := &fakeStore{}
	New(s, nil).Write(context.Background(), Entry{ActorKind: "operator", ActorName: "console", ActorIP: "10.0.0.1",
		Action: "app.deleted", Target: "a1", Detail: map[string]any{"name": "Notes"}})
	if len(s.rows) != 1 {
		t.Fatalf("rows = %d", len(s.rows))
	}
	r := s.rows[0]
	if r.kind != "operator" || r.name != "console" || r.ip != "10.0.0.1" || r.action != "app.deleted" || r.target != "a1" {
		t.Fatalf("row %+v", r)
	}
	if r.detail != `{"name":"Notes"}` {
		t.Errorf("detail = %q", r.detail)
	}
	if d := time.Since(time.Unix(r.at, 0)); d < 0 || d > time.Minute {
		t.Errorf("at %d is not now", r.at)
	}
}

func TestWriteDefaultsTheActorToSystem(t *testing.T) {
	s := &fakeStore{}
	New(s, nil).Write(context.Background(), Entry{Action: "upgrade.started"})
	if s.rows[0].kind != "system" || s.rows[0].detail != "" {
		t.Fatalf("row %+v", s.rows[0])
	}
}

func TestWriteLandsEvenWhenTheRequestWasCancelled(t *testing.T) {
	s := &fakeStore{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	New(s, nil).Write(ctx, Entry{Action: "app.deleted"})
	if len(s.rows) != 1 || s.rows[0].ctxErr != nil {
		t.Fatalf("the write used the cancelled request context: %+v", s.rows)
	}
}

func TestWriteIsBestEffortAndNilSafe(t *testing.T) {
	New(&fakeStore{err: errors.New("disk full")}, nil).Write(context.Background(), Entry{Action: "x"})
	New(nil, nil).Write(context.Background(), Entry{Action: "x"})
	New(nil, nil).WriteSampled(context.Background(), "k", Entry{Action: "x"})
	var l *Logger
	l.Write(context.Background(), Entry{Action: "x"})
	l.WriteSampled(context.Background(), "k", Entry{Action: "x"})
}

func TestWriteSampledKeepsOneRowPerKeyPerMinute(t *testing.T) {
	s := &fakeStore{}
	l := New(s, nil)
	for i := 0; i < 5; i++ {
		l.WriteSampled(context.Background(), "sub|sb1", Entry{Action: "preview.access_allowed"})
	}
	l.WriteSampled(context.Background(), "sub|sb2", Entry{Action: "preview.access_allowed"})
	if len(s.rows) != 2 {
		t.Fatalf("rows = %d, want 2 (one per key)", len(s.rows))
	}
	// A minute later the same key writes again.
	l.mu.Lock()
	l.last["sub|sb1"] = time.Now().Add(-61 * time.Second)
	l.mu.Unlock()
	l.WriteSampled(context.Background(), "sub|sb1", Entry{Action: "preview.access_allowed"})
	if len(s.rows) != 3 {
		t.Fatalf("rows = %d after a minute, want 3", len(s.rows))
	}
}

func TestTokenInvalidRecordsOnlyTheFailure(t *testing.T) {
	s := &fakeStore{}
	New(s, nil).TokenInvalid(context.Background(), "203.0.113.9")
	r := s.rows[0]
	if r.action != "auth.token_invalid" || r.kind != "unknown" || r.ip != "203.0.113.9" || r.detail != "" || r.name != "" {
		t.Fatalf("row %+v", r)
	}
}
