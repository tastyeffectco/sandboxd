package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAppEnvAddsInjectedVariablesLast(t *testing.T) {
	base := []string{"PATH=/bin", "API_KEY=old", "RUNTIMED_PREVIEW_URL=https://p.test"}
	got := appEnv(base, map[string]string{"API_KEY": "new", "DB_URL": "sqlite://x"})
	if !slices.Contains(got, "API_KEY=new") || slices.Contains(got, "API_KEY=old") {
		t.Errorf("injected value must replace the same-named variable: %v", got)
	}
	if !slices.Contains(got, "DB_URL=sqlite://x") || !slices.Contains(got, "PATH=/bin") ||
		!slices.Contains(got, "EXPO_PACKAGER_PROXY_URL=https://p.test") {
		t.Errorf("env: %v", got)
	}
	if len(base) != 3 || base[1] != "API_KEY=old" {
		t.Error("appEnv must not modify its input")
	}
}

func TestEnvOverlaySetReportsChanges(t *testing.T) {
	var e *envOverlay
	if e.set(map[string]string{"A": "1"}) || len(e.snapshot()) != 0 {
		t.Fatal("a nil overlay is a no-op")
	}
	e = &envOverlay{}
	if e.set(nil) || e.set(map[string]string{}) {
		t.Fatal("empty to empty is not a change")
	}
	if !e.set(map[string]string{"A": "1"}) {
		t.Fatal("first value is a change")
	}
	if e.set(map[string]string{"A": "1"}) {
		t.Fatal("same value is not a change")
	}
	if !e.set(map[string]string{"A": "2"}) || !e.set(nil) {
		t.Fatal("new value and removal are changes")
	}
	if got := e.names(); len(got) != 0 {
		t.Fatalf("names after removal: %v", got)
	}
}

// PUT /env reaches the web process (restarted with the new environment), but
// never a coding-agent task's environment: it is kept in memory, not in
// runtimed's own environment.
func TestSetEnvRestartsWebWithTheNewEnvironmentAndNotTasks(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "web.log")
	marker := filepath.Join(dir, "started")
	a := &app{appDir: dir, runtimeDir: dir, log: quietLog(), env: &envOverlay{}}
	a.web = newProcess("web", "web", dir, `echo "key=$VAULT_TEST_KEY" >> `+marker+`; sleep 300`, logPath, a.log)
	a.web.env = a.env
	ctx := t.Context()
	go a.web.supervise(ctx)
	t.Cleanup(a.web.stop)
	waitFor(t, func() bool { b, _ := os.ReadFile(marker); return strings.Contains(string(b), "key=\n") }, "web started without the key")

	rec := httptest.NewRecorder()
	a.handleSetEnv(rec, httptest.NewRequest(http.MethodPut, "/env", strings.NewReader(`{"env":{"VAULT_TEST_KEY":"s3cret"}}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"restarted":true`) {
		t.Fatalf("PUT /env: %d %s", rec.Code, rec.Body)
	}
	waitFor(t, func() bool { b, _ := os.ReadFile(marker); return strings.Contains(string(b), "key=s3cret") }, "web restarted with the key")

	// Unchanged: no restart.
	rec = httptest.NewRecorder()
	a.handleSetEnv(rec, httptest.NewRequest(http.MethodPut, "/env", strings.NewReader(`{"env":{"VAULT_TEST_KEY":"s3cret"}}`)))
	if !strings.Contains(rec.Body.String(), `"changed":false`) {
		t.Fatalf("second PUT /env: %s", rec.Body)
	}
	// A bad name is refused.
	rec = httptest.NewRecorder()
	a.handleSetEnv(rec, httptest.NewRequest(http.MethodPut, "/env", strings.NewReader(`{"env":{"BAD=NAME":"x"}}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad name: %d", rec.Code)
	}

	// Tasks build their environment from runtimed's own: the injected value is
	// not there.
	for _, kv := range agentEnv("opencode", nil) {
		if strings.HasPrefix(kv, "VAULT_TEST_KEY=") {
			t.Fatalf("a task's environment carries the injected secret: %s", kv)
		}
	}
	if os.Getenv("VAULT_TEST_KEY") != "" {
		t.Fatal("the injected environment must not reach runtimed's own environment")
	}
}
