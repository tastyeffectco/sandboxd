package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/audit"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/auth"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/dictation"
)

const dictationSecretText = "my secret dictated sentence"

// The fake runner prints a transcript that tests check never reaches a log
// or the audit trail.
const dictationFakeRunner = `#!/bin/sh
echo '{"text":"` + dictationSecretText + `","language":"de","ttft_ms":1,"decode_tps":1}'
`

var dictationWAV = append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 40)...)

func dictationSum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// newDictationServer returns a Server wired to a dictation Manager whose
// downloads come from a local fake server (nothing leaves the test).
func newDictationServer(t *testing.T) (*Server, *bytes.Buffer, *captureAudit, *atomic.Bool) {
	t.Helper()
	runner, model := []byte(dictationFakeRunner), []byte("fake model")
	var broken atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/runner":
			w.Write(runner)
		case "/model":
			w.Write(model)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	m := dictation.New(filepath.Join(t.TempDir(), "dictation"), logger)
	m.Runner = dictation.Artifact{Name: "runner", URL: srv.URL + "/runner", Size: int64(len(runner)), SHA256: dictationSum(runner), Exec: true}
	m.Model = dictation.Artifact{Name: "model.cact", URL: srv.URL + "/model", Size: int64(len(model)), SHA256: dictationSum(model)}
	ca := &captureAudit{}
	return &Server{Dictation: m, Log: logger, Audit: audit.New(ca, logger)}, logs, ca, &broken
}

func dictationReq(h http.HandlerFunc, method, target string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, bytes.NewReader(body))
	r = r.WithContext(auth.WithActor(r.Context(), auth.Actor{Name: cfgTenant, Kind: "service"}))
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func decodeDictationStatus(t *testing.T, w *httptest.ResponseRecorder) v1DictationStatus {
	t.Helper()
	var st v1DictationStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatalf("bad json %s: %v", w.Body, err)
	}
	return st
}

func TestDictationStatusAndPrepare(t *testing.T) {
	s, _, _, _ := newDictationServer(t)
	w := dictationReq(s.v1GetDictation, "GET", "/v1/dictation", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", w.Code, w.Body)
	}
	st := decodeDictationStatus(t, w)
	if st.Status != "not_downloaded" || st.DownloadBytes == 0 || strings.Join(st.Languages, ",") != "en,de,fr,es,it,nl,pl" {
		t.Fatalf("status = %+v", st)
	}
	w = dictationReq(s.v1PrepareDictation, "POST", "/v1/dictation/prepare", nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("prepare: %d %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		st = decodeDictationStatus(t, dictationReq(s.v1GetDictation, "GET", "/v1/dictation", nil))
		if st.Status == "ready" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never ready: %+v", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Prepare again: idempotent.
	if st := decodeDictationStatus(t, dictationReq(s.v1PrepareDictation, "POST", "/v1/dictation/prepare", nil)); st.Status != "ready" {
		t.Fatalf("second prepare = %+v", st)
	}
}

func TestTranscribeDownloadsThenTranscribes(t *testing.T) {
	s, logs, ca, _ := newDictationServer(t)
	w := dictationReq(s.v1Transcribe, "POST", "/v1/transcribe?language=de", dictationWAV)
	if w.Code != http.StatusOK {
		t.Fatalf("transcribe: %d %s", w.Code, w.Body)
	}
	var res struct{ Text, Language string }
	json.Unmarshal(w.Body.Bytes(), &res)
	if res.Text != dictationSecretText || res.Language != "de" {
		t.Fatalf("result = %s", w.Body)
	}
	joined := strings.Join(ca.rows, "\n")
	if !strings.Contains(joined, "dictation.transcribe") || !strings.Contains(joined, fmt.Sprintf(`"bytes":%d`, len(dictationWAV))) {
		t.Fatalf("audit = %q", joined)
	}
	if strings.Contains(joined, dictationSecretText) || strings.Contains(logs.String(), dictationSecretText) {
		t.Fatal("dictated text leaked into the audit trail or the log")
	}
}

func TestTranscribeRejectsNonWAV(t *testing.T) {
	s, _, ca, _ := newDictationServer(t)
	w := dictationReq(s.v1Transcribe, "POST", "/v1/transcribe", []byte("OggS this is not a wav file"))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "isn't a WAV file") {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if len(ca.rows) != 0 {
		t.Fatalf("audited a rejected request: %v", ca.rows)
	}
}

func TestTranscribeTooBig(t *testing.T) {
	s, _, _, _ := newDictationServer(t)
	big := append(append([]byte{}, dictationWAV...), make([]byte, maxDictationBytes)...)
	w := dictationReq(s.v1Transcribe, "POST", "/v1/transcribe", big)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	// Without a Content-Length the reader cap still applies.
	r := httptest.NewRequest("POST", "/v1/transcribe", io.MultiReader(bytes.NewReader(big)))
	r.ContentLength = -1
	w = httptest.NewRecorder()
	s.v1Transcribe(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked: got %d %s", w.Code, w.Body)
	}
}

func TestTranscribeDownloadFails(t *testing.T) {
	s, _, _, broken := newDictationServer(t)
	broken.Store(true)
	w := dictationReq(s.v1Transcribe, "POST", "/v1/transcribe", dictationWAV)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "one-time 18 MB download") {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	st := decodeDictationStatus(t, dictationReq(s.v1GetDictation, "GET", "/v1/dictation", nil))
	if st.Status != "failed" || !strings.Contains(st.Error, "internet connection") || strings.Contains(st.Error, "HTTP") {
		t.Fatalf("status = %+v", st)
	}
	// The connection comes back: the next call retries and succeeds.
	broken.Store(false)
	if w := dictationReq(s.v1Transcribe, "POST", "/v1/transcribe", dictationWAV); w.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
}

func TestDictationUnavailable(t *testing.T) {
	for _, s := range []*Server{{}, {Dictation: &dictation.Manager{}}} {
		for _, h := range []http.HandlerFunc{s.v1GetDictation, s.v1PrepareDictation, s.v1Transcribe} {
			if w := dictationReq(h, "POST", "/", dictationWAV); w.Code != http.StatusNotImplemented {
				t.Fatalf("got %d %s", w.Code, w.Body)
			}
		}
	}
}

func TestSettingsDictationCapability(t *testing.T) {
	s, _, _, _ := newDictationServer(t)
	w := httptest.NewRecorder()
	s.v1GetSettings(w, httptest.NewRequest("GET", "/v1/settings", nil))
	var got struct {
		Capabilities map[string]bool `json:"capabilities"`
	}
	json.Unmarshal(w.Body.Bytes(), &got)
	if !got.Capabilities["dictation"] {
		t.Fatalf("capabilities = %v", got.Capabilities)
	}
	w = httptest.NewRecorder()
	(&Server{}).v1GetSettings(w, httptest.NewRequest("GET", "/v1/settings", nil))
	got.Capabilities = nil
	json.Unmarshal(w.Body.Bytes(), &got)
	if v, ok := got.Capabilities["dictation"]; !ok || v {
		t.Fatalf("no manager: capabilities = %v", got.Capabilities)
	}
}
