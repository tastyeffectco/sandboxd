package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMiddlewareGivesEachRequestAnIDAndLogsIt(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	var seen string
	h := Middleware(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestID(r.Context())
		w.WriteHeader(http.StatusTeapot)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/apps", nil))

	rid := rec.Header().Get("X-Request-Id")
	if len(rid) != 26 || rid != seen {
		t.Fatalf("header id %q, handler saw %q: want the same 26-character ULID", rid, seen)
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line is not JSON: %q", buf.String())
	}
	if line["msg"] != "http" || line["request_id"] != rid || line["method"] != "GET" ||
		line["path"] != "/v1/apps" || line["status"] != float64(http.StatusTeapot) {
		t.Fatalf("log line %v", line)
	}
}

func TestMiddlewareLogsStatus200WhenTheHandlerNeverSetsOne(t *testing.T) {
	var buf bytes.Buffer
	h := Middleware(slog.New(slog.NewJSONHandler(&buf, nil)), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	var line map[string]any
	_ = json.Unmarshal(buf.Bytes(), &line)
	if line["status"] != float64(200) {
		t.Fatalf("status = %v", line["status"])
	}
}

func TestRequestIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		id := newRequestID()
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestRequestIDIsEmptyOutsideTheMiddleware(t *testing.T) {
	if id := RequestID(context.Background()); id != "" {
		t.Fatalf("RequestID = %q", id)
	}
}

func TestTheWrapperKeepsStreamingAndUpgrades(t *testing.T) {
	// A streaming handler must still be able to flush through the logging wrapper.
	var flushed bool
	h := Middleware(slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("the wrapper hides http.Flusher")
		}
		f.Flush()
		flushed = true
		if _, ok := w.(http.Hijacker); !ok {
			t.Fatal("the wrapper hides http.Hijacker")
		}
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/events", nil))
	if !flushed || !rec.Flushed {
		t.Fatal("Flush did not reach the underlying writer")
	}
	// httptest.ResponseRecorder can't be hijacked: the wrapper says so instead of panicking.
	sw := &statusWriter{ResponseWriter: httptest.NewRecorder()}
	if _, _, err := sw.Hijack(); err == nil {
		t.Fatal("want an error when the underlying writer can't be hijacked")
	}
}
