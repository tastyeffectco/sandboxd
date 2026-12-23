// Package dictation turns a short voice recording into text, on this machine.
//
// It uses Cactus (https://github.com/cactus-compute/cactus, Apache-2.0) and
// its Whistle speech-to-text model. Both are downloaded once, on first use,
// from pinned URLs and checked against a pinned size and SHA-256 before they
// are kept. After that no network is needed: the runner reads a WAV file and
// prints one JSON line with the text.
//
// Privacy: the audio and the text never leave the machine. The audio lives
// in a private temp file for the length of one run, and neither the audio nor
// the text is logged by this package.
package dictation

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Artifact is one pinned download: where it comes from, what it must be, and
// the file name it is kept under in the dictation directory.
type Artifact struct {
	Name   string // file name under Dir; include the version so a bump is a new file
	URL    string
	Size   int64
	SHA256 string
	Exec   bool // kept as 0755 (the runner) rather than 0644
}

// Pinned artifacts. A version bump is one edit here: new URL, size and sum
// (and a new Name, so the old file is replaced rather than reused).
const cactusBase = "https://huggingface.co/Cactus-Compute/cactus/resolve/d5ad8824d2f5305114f9b2eceb1e7c682b4edfc1/releases/4.2.2/"

// runners maps runtime.GOARCH (linux only) to the Cactus runner build.
var runners = map[string]Artifact{
	"arm64": {
		Name:   "cactus-4.2.2-linux-arm64",
		URL:    cactusBase + "linux-arm64/cactus",
		Size:   1647680,
		SHA256: "8091281af441f5c3b8dfa284a5b68df42ed92bb46628d14d2b5d5c6ba7352fee",
		Exec:   true,
	},
	"amd64": {
		Name:   "cactus-4.2.2-linux-x86_64",
		URL:    cactusBase + "linux-x86_64/cactus",
		Size:   1774496,
		SHA256: "30b8a3b8590b44ab7fe54424eff9e187f3ba73c5bc73e1784019063bec52cc65",
		Exec:   true,
	},
}

// whistle is the speech-to-text model.
var whistle = Artifact{
	Name:   "whistle-88cb00e.cact",
	URL:    "https://huggingface.co/Cactus-Compute/whistle/resolve/88cb00eeb8928ddbcd410b491584f938ba030b07/whistle.cact",
	Size:   16919407,
	SHA256: "b6e02f048568ac5d01a2042556c658061e699acbc0aa2a1439f52f3d461dffeb",
}

// Languages Whistle understands. It detects the language on its own; a client
// may pass one of these to force it.
var Languages = []string{"en", "de", "fr", "es", "it", "nl", "pl"}

// Status values.
const (
	StateNotDownloaded = "not_downloaded"
	StateDownloading   = "downloading"
	StateReady         = "ready"
	StateFailed        = "failed"
)

// Errors a caller can tell apart.
var (
	ErrUnsupported   = errors.New("dictation is not available on this platform (" + runtime.GOOS + "/" + runtime.GOARCH + ")")
	ErrDownload      = errors.New("dictation download failed")
	ErrNotWAV        = errors.New("audio is not a RIFF WAV file")
	ErrTranscription = errors.New("transcription failed")
)

// Status is a snapshot of the download state.
type Status struct {
	State           string `json:"status"`
	TotalBytes      int64  `json:"download_bytes"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	Error           string `json:"error,omitempty"`
}

// Result is one transcription.
type Result struct {
	Text     string `json:"text"`
	Language string `json:"language"`
}

// Manager owns the dictation directory: the download and the runs.
// The zero value is not usable; build one with New.
type Manager struct {
	Dir    string
	Runner Artifact // zero Name → unsupported platform
	Model  Artifact
	HTTP   *http.Client
	Log    *slog.Logger
	// Timeout bounds one transcription run. DownloadTimeout bounds the whole
	// one-time download.
	Timeout         time.Duration
	DownloadTimeout time.Duration

	mu      sync.Mutex
	checked bool          // the on-disk files have been looked at once
	state   string        // one of the State* values
	lastErr string        // plain error of the last failed download
	done    chan struct{} // closed when the running download ends; nil when idle
	got     atomic.Int64  // bytes fetched by the running download

	runs chan struct{} // bounds concurrent transcriptions
}

// New builds a Manager for dir using the pinned artifacts for this platform.
func New(dir string, log *slog.Logger) *Manager {
	m := &Manager{
		Dir:             dir,
		Model:           whistle,
		HTTP:            &http.Client{},
		Log:             log,
		Timeout:         60 * time.Second,
		DownloadTimeout: 15 * time.Minute,
	}
	if runtime.GOOS == "linux" {
		m.Runner = runners[runtime.GOARCH]
	}
	return m
}

// Supported reports whether this platform has a runner build.
func (m *Manager) Supported() bool { return m != nil && m.Runner.Name != "" }

// TotalBytes is the size of the one-time download.
func (m *Manager) TotalBytes() int64 { return m.Runner.Size + m.Model.Size }

func (m *Manager) logger() *slog.Logger {
	if m.Log != nil {
		return m.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// Status reports the current download state.
func (m *Manager) Status() Status {
	if !m.Supported() {
		return Status{State: StateFailed, Error: ErrUnsupported.Error()}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checkLocked()
	st := Status{State: m.state, TotalBytes: m.TotalBytes(), Error: m.lastErr}
	switch m.state {
	case StateReady:
		st.DownloadedBytes = st.TotalBytes
	case StateDownloading:
		st.DownloadedBytes = m.got.Load()
	}
	return st
}

// checkLocked looks at the files on disk once, so a restart finds an earlier
// download. Callers hold m.mu.
func (m *Manager) checkLocked() {
	if m.checked {
		return
	}
	m.checked = true
	m.state = StateNotDownloaded
	if verifyFile(m.path(m.Runner), m.Runner) == nil && verifyFile(m.path(m.Model), m.Model) == nil {
		m.state = StateReady
	}
}

func (m *Manager) path(a Artifact) string { return filepath.Join(m.Dir, a.Name) }

// Prepare starts the download in the background if it isn't done or running.
// It never blocks.
func (m *Manager) Prepare() {
	if !m.Supported() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.startLocked()
}

// startLocked starts a download unless one is running or the files are ready,
// and returns the channel that closes when the files are settled (nil when
// already ready). Callers hold m.mu.
func (m *Manager) startLocked() chan struct{} {
	m.checkLocked()
	switch m.state {
	case StateReady:
		return nil
	case StateDownloading:
		return m.done
	}
	m.state, m.lastErr = StateDownloading, ""
	m.got.Store(0)
	done := make(chan struct{})
	m.done = done
	go func() {
		// Detached from any request: one person closing the page must not
		// abort the download everybody else is waiting on.
		ctx, cancel := context.WithTimeout(context.Background(), m.DownloadTimeout)
		defer cancel()
		err := m.download(ctx)
		m.mu.Lock()
		if err != nil {
			m.state, m.lastErr = StateFailed, err.Error()
			m.logger().Warn("dictation: download failed", "err", err.Error())
		} else {
			m.state = StateReady
			m.logger().Info("dictation: ready", "dir", m.Dir)
		}
		m.done = nil
		m.mu.Unlock()
		close(done)
	}()
	return done
}

// Ensure makes sure the runner and model are on disk, downloading them on first
// use. Concurrent callers share one download. It returns when the files are
// ready, the download failed (an error wrapping ErrDownload), or ctx ends;
// ctx ending does not stop the download.
func (m *Manager) Ensure(ctx context.Context) error {
	if !m.Supported() {
		return ErrUnsupported
	}
	m.mu.Lock()
	done := m.startLocked()
	m.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == StateReady {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrDownload, m.lastErr)
}

// download fetches every missing or wrong artifact, then removes files left by
// older versions.
func (m *Manager) download(ctx context.Context) error {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	for _, a := range []Artifact{m.Runner, m.Model} {
		if verifyFile(m.path(a), a) == nil {
			m.got.Add(a.Size)
			continue
		}
		if err := m.fetch(ctx, a); err != nil {
			return fmt.Errorf("%s: %w", a.Name, err)
		}
	}
	m.removeStale()
	return nil
}

// fetch downloads one artifact to a temp file in Dir, checks its size and
// sum, and renames it into place. A bad file is never kept.
func (m *Manager) fetch(ctx context.Context, a Artifact) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return err
	}
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(m.Dir, ".download-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	h := sha256.New()
	// Read one byte past the pinned size so an oversized body is caught
	// without reading an unbounded stream.
	n, err := io.Copy(io.MultiWriter(tmp, h, progress{&m.got}), io.LimitReader(resp.Body, a.Size+1))
	if err != nil {
		return err
	}
	if n != a.Size {
		return fmt.Errorf("size mismatch: got %d bytes, want %d", n, a.Size)
	}
	if sum := hex.EncodeToString(h.Sum(nil)); sum != a.SHA256 {
		return fmt.Errorf("checksum mismatch: got %s", sum)
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if a.Exec {
		mode = 0o755
	}
	if err = os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), m.path(a))
}

// removeStale deletes files in Dir that the current pins don't name (older
// versions, leftover temp files). Only runs right after a successful download,
// while no other download can be writing.
func (m *Manager) removeStale() {
	entries, err := os.ReadDir(m.Dir)
	if err != nil {
		return
	}
	keep := map[string]bool{m.Runner.Name: true, m.Model.Name: true, "clips": true}
	for _, e := range entries {
		if !keep[e.Name()] {
			os.RemoveAll(filepath.Join(m.Dir, e.Name()))
		}
	}
}

type progress struct{ n *atomic.Int64 }

func (p progress) Write(b []byte) (int, error) { p.n.Add(int64(len(b))); return len(b), nil }

// verifyFile checks a kept file's size and sum.
func verifyFile(path string, a Artifact) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() != a.Size {
		return fmt.Errorf("size mismatch")
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return fmt.Errorf("checksum mismatch")
	}
	return nil
}

// IsWAV reports whether b starts like a RIFF WAVE file.
func IsWAV(b []byte) bool {
	return len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WAVE"
}

// NormalizeLanguage maps a client language ("en", "en-US", "FR_fr") to one of
// Languages, or "" (let Whistle detect it) when it isn't one of them.
func NormalizeLanguage(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	for _, l := range Languages {
		if l == lang {
			return l
		}
	}
	return ""
}

// maxConcurrentRuns bounds parallel transcriptions (~40 MB and up to four
// cores each).
const maxConcurrentRuns = 2

// Transcribe turns a WAV recording into text. The files must be ready (call
// Ensure first). language is optional; anything outside Languages is ignored
// and the language is detected.
func (m *Manager) Transcribe(ctx context.Context, wav []byte, language string) (Result, error) {
	if !m.Supported() {
		return Result{}, ErrUnsupported
	}
	if !IsWAV(wav) {
		return Result{}, ErrNotWAV
	}
	m.mu.Lock()
	m.checkLocked()
	ready := m.state == StateReady
	if m.runs == nil {
		m.runs = make(chan struct{}, maxConcurrentRuns)
	}
	runs := m.runs
	m.mu.Unlock()
	if !ready {
		return Result{}, fmt.Errorf("%w: not downloaded", ErrDownload)
	}

	select {
	case runs <- struct{}{}:
		defer func() { <-runs }()
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}

	// Private temp dir under Dir (0700) holding one 0600 file per run.
	clips := filepath.Join(m.Dir, "clips")
	if err := os.MkdirAll(clips, 0o700); err != nil {
		return Result{}, err
	}
	f, err := os.CreateTemp(clips, "clip-*.wav")
	if err != nil {
		return Result{}, err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(wav); err != nil {
		f.Close()
		return Result{}, err
	}
	if err := f.Close(); err != nil {
		return Result{}, err
	}

	timeout := m.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"--model", m.path(m.Model), "--audio", f.Name(), "--threads", strconv.Itoa(runnerThreads(runtime.NumCPU()))}
	if l := NormalizeLanguage(language); l != "" {
		args = append(args, "--audio-language", l)
	}
	cmd := exec.CommandContext(rctx, m.path(m.Runner), args...)
	cmd.Dir = m.Dir
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &stdout, max: 1 << 20}
	cmd.Stderr = &limitedBuffer{buf: &stderr, max: 64 << 10}
	start := time.Now()
	if err := cmd.Run(); err != nil {
		// stderr is not logged: it may echo what was said.
		if rctx.Err() == context.DeadlineExceeded {
			return Result{}, fmt.Errorf("%w: took longer than %s", ErrTranscription, timeout)
		}
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, fmt.Errorf("%w: %v", ErrTranscription, err)
	}
	res, err := parseOutput(stdout.Bytes())
	if err != nil {
		return Result{}, err
	}
	m.logger().Debug("dictation: transcribed", "bytes", len(wav), "ms", time.Since(start).Milliseconds())
	return res, nil
}

// parseOutput reads the last JSON object line the runner printed.
func parseOutput(out []byte) (Result, error) {
	var last []byte
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) > 0 && line[0] == '{' {
			last = append(last[:0], line...)
		}
	}
	if last == nil {
		return Result{}, fmt.Errorf("%w: no result from the runner", ErrTranscription)
	}
	var r struct {
		Text     *string `json:"text"`
		Language string  `json:"language"`
	}
	if err := json.Unmarshal(last, &r); err != nil || r.Text == nil {
		return Result{}, fmt.Errorf("%w: unreadable result from the runner", ErrTranscription)
	}
	return Result{Text: strings.TrimSpace(*r.Text), Language: r.Language}, nil
}

// limitedBuffer keeps at most max bytes and drops the rest, so a runaway
// child can't grow memory without bound.
type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := l.max - l.buf.Len(); room > 0 {
		if len(p) > room {
			l.buf.Write(p[:room])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

// runnerThreads is the worker count passed to the runner. Its own default
// can pick every logical CPU, and on an x86 laptop under WSL (12 logical
// CPUs, hyper-threaded) that made decoding crawl: 6 tokens/s and ~11 s per
// clip, against ~105 tokens/s and ~2.8 s with 4 threads. Half the logical
// CPUs (roughly the physical cores), between 1 and 4.
func runnerThreads(cpus int) int {
	t := cpus / 2
	if t < 1 {
		t = 1
	}
	if t > 4 {
		t = 4
	}
	return t
}
