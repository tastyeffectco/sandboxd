package dictation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRunner is a shell script standing in for the cactus binary. It prints
// its arguments on stderr (never surfaced) and a fixed JSON line, except when
// told to fail or hang by the FAKE_MODE file next to it.
const fakeRunner = `#!/bin/sh
dir=$(dirname "$0")
mode=$(cat "$dir/FAKE_MODE" 2>/dev/null)
echo "$@" > "$dir/FAKE_ARGS"
# Record the audio path so the test can check it was removed.
while [ $# -gt 0 ]; do [ "$1" = "--audio" ] && echo "$2" > "$dir/FAKE_AUDIO"; shift; done
case "$mode" in
  fail) echo "boom" >&2; exit 3 ;;
  hang) exec sleep 30 ;;
  garbage) echo "not json" ;;
  *) echo "loading model..."; echo '{"text":" hello world ","language":"en","ttft_ms":1.0,"decode_tps":2.0}' ;;
esac
`

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

type fakeServer struct {
	*httptest.Server
	hits   atomic.Int64
	files  map[string][]byte
	gate   chan struct{} // when non-nil, downloads wait until it is closed
	status int
}

func newFakeServer(t *testing.T, files map[string][]byte) *fakeServer {
	fs := &fakeServer{files: files}
	fs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fs.hits.Add(1)
		if fs.gate != nil {
			<-fs.gate
		}
		if fs.status != 0 {
			w.WriteHeader(fs.status)
			return
		}
		b, ok := fs.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(fs.Close)
	return fs
}

// newTestManager returns a Manager whose pinned artifacts point at a fake
// server serving a fake runner and a fake model.
func newTestManager(t *testing.T) (*Manager, *fakeServer) {
	t.Helper()
	runner := []byte(fakeRunner)
	model := []byte("fake whistle model bytes")
	fs := newFakeServer(t, map[string][]byte{"/runner": runner, "/model": model})
	m := New(filepath.Join(t.TempDir(), "dictation"), nil)
	m.Runner = Artifact{Name: "runner-1", URL: fs.URL + "/runner", Size: int64(len(runner)), SHA256: sum(runner), Exec: true}
	m.Model = Artifact{Name: "model-1.cact", URL: fs.URL + "/model", Size: int64(len(model)), SHA256: sum(model)}
	return m, fs
}

var wav = append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 40)...)

func TestEnsureDownloadsAndVerifies(t *testing.T) {
	m, fs := newTestManager(t)
	if st := m.Status(); st.State != StateNotDownloaded || st.TotalBytes != m.Runner.Size+m.Model.Size {
		t.Fatalf("initial status = %+v", st)
	}
	if err := m.Ensure(context.Background()); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	st := m.Status()
	if st.State != StateReady || st.DownloadedBytes != st.TotalBytes {
		t.Fatalf("status after Ensure = %+v", st)
	}
	fi, err := os.Stat(filepath.Join(m.Dir, m.Runner.Name))
	if err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("runner mode = %v, %v", fi, err)
	}
	fi, err = os.Stat(filepath.Join(m.Dir, m.Model.Name))
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("model mode = %v, %v", fi, err)
	}
	// A second Ensure is a no-op.
	hits := fs.hits.Load()
	if err := m.Ensure(context.Background()); err != nil || fs.hits.Load() != hits {
		t.Fatalf("second Ensure: err=%v hits %d→%d", err, hits, fs.hits.Load())
	}
	// A fresh Manager over the same dir finds the files (a restart).
	m2 := New(m.Dir, nil)
	m2.Runner, m2.Model, m2.HTTP = m.Runner, m.Model, m.HTTP
	if st := m2.Status(); st.State != StateReady {
		t.Fatalf("restart status = %+v", st)
	}
}

func TestEnsureChecksumMismatchKeepsNothing(t *testing.T) {
	m, fs := newTestManager(t)
	fs.files["/model"] = []byte("tampered model bytes!!!!") // same length, wrong sum
	err := m.Ensure(context.Background())
	if !errors.Is(err, ErrDownload) || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("Ensure err = %v", err)
	}
	if st := m.Status(); st.State != StateFailed || st.Error == "" {
		t.Fatalf("status = %+v", st)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, m.Model.Name)); !os.IsNotExist(err) {
		t.Fatalf("bad model was kept: %v", err)
	}
	entries, _ := os.ReadDir(m.Dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".download-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
	// Fixing the source and retrying recovers.
	fs.files["/model"] = []byte("fake whistle model bytes")
	if err := m.Ensure(context.Background()); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestEnsureSizeMismatchAndHTTPError(t *testing.T) {
	m, fs := newTestManager(t)
	fs.files["/runner"] = append(fs.files["/runner"], '\n')
	if err := m.Ensure(context.Background()); err == nil || !strings.Contains(err.Error(), "size mismatch") {
		t.Fatalf("oversized: %v", err)
	}
	fs.status = http.StatusBadGateway
	if err := m.Ensure(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("http error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, m.Runner.Name)); !os.IsNotExist(err) {
		t.Fatalf("bad runner was kept: %v", err)
	}
}

func TestEnsureConcurrentCallersShareOneDownload(t *testing.T) {
	m, fs := newTestManager(t)
	fs.gate = make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- m.Ensure(context.Background()) }()
	}
	// Wait until the download is in flight, then check status and Prepare.
	deadline := time.Now().Add(5 * time.Second)
	for fs.hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if st := m.Status(); st.State != StateDownloading {
		t.Fatalf("status during download = %+v", st)
	}
	m.Prepare() // idempotent while running
	close(fs.gate)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Ensure: %v", err)
		}
	}
	if got := fs.hits.Load(); got != 2 { // one runner + one model
		t.Fatalf("server hits = %d, want 2", got)
	}
}

func TestEnsureContextEndsWithoutStoppingDownload(t *testing.T) {
	m, fs := newTestManager(t)
	fs.gate = make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := m.Ensure(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Ensure err = %v", err)
	}
	close(fs.gate)
	if err := m.Ensure(context.Background()); err != nil {
		t.Fatalf("Ensure after: %v", err)
	}
}

func TestPrepareRunsInBackground(t *testing.T) {
	m, _ := newTestManager(t)
	m.Prepare()
	deadline := time.Now().Add(5 * time.Second)
	for m.Status().State != StateReady {
		if time.Now().After(deadline) {
			t.Fatalf("not ready: %+v", m.Status())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRemovesStaleVersions(t *testing.T) {
	m, _ := newTestManager(t)
	os.MkdirAll(m.Dir, 0o755)
	old := filepath.Join(m.Dir, "cactus-0.0.1-linux-arm64")
	os.WriteFile(old, []byte("old"), 0o755)
	if err := m.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("stale file kept: %v", err)
	}
}

func TestUnsupported(t *testing.T) {
	m := &Manager{Dir: t.TempDir()}
	if m.Supported() {
		t.Fatal("zero runner should be unsupported")
	}
	if err := m.Ensure(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Ensure: %v", err)
	}
	if _, err := m.Transcribe(context.Background(), wav, ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Transcribe: %v", err)
	}
	if st := m.Status(); st.State != StateFailed || st.Error == "" {
		t.Fatalf("status = %+v", st)
	}
}

func readyManager(t *testing.T) *Manager {
	t.Helper()
	m, _ := newTestManager(t)
	if err := m.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	return m
}

func setMode(t *testing.T, m *Manager, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(m.Dir, "FAKE_MODE"), []byte(mode), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTranscribe(t *testing.T) {
	m := readyManager(t)
	res, err := m.Transcribe(context.Background(), wav, "")
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if res.Text != "hello world" || res.Language != "en" {
		t.Fatalf("result = %+v", res)
	}
	args, _ := os.ReadFile(filepath.Join(m.Dir, "FAKE_ARGS"))
	if strings.Contains(string(args), "--audio-language") {
		t.Fatalf("unexpected args: %s", args)
	}
	if !strings.Contains(string(args), "--threads ") {
		t.Fatalf("thread count not passed (the runner's default was ~4x slower on a WSL laptop): %s", args)
	}
	if !strings.Contains(string(args), "--model "+filepath.Join(m.Dir, m.Model.Name)) {
		t.Fatalf("model not passed: %s", args)
	}
	audio, _ := os.ReadFile(filepath.Join(m.Dir, "FAKE_AUDIO"))
	if p := strings.TrimSpace(string(audio)); p == "" {
		t.Fatal("audio path not recorded")
	} else if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("temp audio not removed: %v", err)
	}
	fi, err := os.Stat(filepath.Join(m.Dir, "clips"))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("clips dir: %v %v", fi, err)
	}
}

func TestTranscribeLanguage(t *testing.T) {
	m := readyManager(t)
	for lang, want := range map[string]string{
		"de": "--audio-language de", "fr-FR": "--audio-language fr", "PL": "--audio-language pl",
		"ja": "", "x; rm -rf /": "",
	} {
		if _, err := m.Transcribe(context.Background(), wav, lang); err != nil {
			t.Fatalf("%q: %v", lang, err)
		}
		args, _ := os.ReadFile(filepath.Join(m.Dir, "FAKE_ARGS"))
		has := strings.Contains(string(args), "--audio-language")
		if want == "" && has || want != "" && !strings.Contains(string(args), want) {
			t.Fatalf("%q → args %s, want %q", lang, args, want)
		}
	}
}

func TestTranscribeErrors(t *testing.T) {
	m := readyManager(t)
	if _, err := m.Transcribe(context.Background(), []byte("ID3 mp3 data......"), ""); !errors.Is(err, ErrNotWAV) {
		t.Fatalf("non-wav: %v", err)
	}
	setMode(t, m, "fail")
	if _, err := m.Transcribe(context.Background(), wav, ""); !errors.Is(err, ErrTranscription) {
		t.Fatalf("fail: %v", err)
	}
	setMode(t, m, "garbage")
	if _, err := m.Transcribe(context.Background(), wav, ""); !errors.Is(err, ErrTranscription) {
		t.Fatalf("garbage: %v", err)
	}
	setMode(t, m, "hang")
	m.Timeout = 200 * time.Millisecond
	start := time.Now()
	if _, err := m.Transcribe(context.Background(), wav, ""); !errors.Is(err, ErrTranscription) {
		t.Fatalf("hang: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("timeout not enforced: %s", time.Since(start))
	}
}

func TestTranscribeBeforeDownload(t *testing.T) {
	m, _ := newTestManager(t)
	if _, err := m.Transcribe(context.Background(), wav, ""); !errors.Is(err, ErrDownload) {
		t.Fatalf("err = %v", err)
	}
}

func TestPinnedTable(t *testing.T) {
	for arch, a := range runners {
		if a.Name == "" || !strings.HasPrefix(a.URL, "https://") || len(a.SHA256) != 64 || a.Size <= 0 || !a.Exec {
			t.Errorf("runner %s badly pinned: %+v", arch, a)
		}
	}
	if whistle.Exec || len(whistle.SHA256) != 64 || !strings.HasPrefix(whistle.URL, "https://") {
		t.Errorf("model badly pinned: %+v", whistle)
	}
	total := runners["arm64"].Size + whistle.Size
	if total < 18_000_000 || total > 19_000_000 {
		t.Errorf("download is %d bytes; docs and UI say about 18 MB", total)
	}
}

func TestNormalizeLanguageAndIsWAV(t *testing.T) {
	if NormalizeLanguage("en_GB") != "en" || NormalizeLanguage("") != "" || NormalizeLanguage("zz") != "" {
		t.Fatal("NormalizeLanguage")
	}
	if !IsWAV(wav) || IsWAV([]byte("RIFF")) || IsWAV([]byte("RIFF\x00\x00\x00\x00AVI LIST")) {
		t.Fatal("IsWAV")
	}
}

func TestRunnerThreadsStaysBetweenOneAndFour(t *testing.T) {
	for cpus, want := range map[int]int{1: 1, 2: 1, 4: 2, 8: 4, 12: 4, 64: 4} {
		if got := runnerThreads(cpus); got != want {
			t.Errorf("runnerThreads(%d) = %d, want %d", cpus, got, want)
		}
	}
}
