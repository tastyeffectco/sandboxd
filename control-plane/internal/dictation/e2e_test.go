package dictation

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestRealCactus runs the real runner and model on a real recording. It is
// skipped unless SANDBOXD_DICTATION_E2E_DIR names a directory holding the
// pinned runner ("cactus"), the model ("whistle.cact") and the clip
// ("1.wav", "He hoped there would be stew for dinner..."). It never downloads.
func TestRealCactus(t *testing.T) {
	src := os.Getenv("SANDBOXD_DICTATION_E2E_DIR")
	if src == "" {
		t.Skip("set SANDBOXD_DICTATION_E2E_DIR to run the real Cactus binary")
	}
	m := New(t.TempDir(), nil)
	if !m.Supported() {
		t.Skipf("no runner for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	copyFile(t, filepath.Join(src, "cactus"), filepath.Join(m.Dir, m.Runner.Name), 0o755)
	copyFile(t, filepath.Join(src, "whistle.cact"), filepath.Join(m.Dir, m.Model.Name), 0o644)
	if st := m.Status(); st.State != StateReady {
		t.Fatalf("pinned files don't verify: %+v", st)
	}
	clip, err := os.ReadFile(filepath.Join(src, "1.wav"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := m.Transcribe(context.Background(), clip, "en")
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if !strings.Contains(strings.ToLower(res.Text), "stew for dinner") || res.Language != "en" {
		t.Fatalf("result = %+v", res)
	}
	t.Logf("text: %q", res.Text)
}

func copyFile(t *testing.T, from, to string, mode os.FileMode) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, mode); err != nil {
		t.Fatal(err)
	}
}
