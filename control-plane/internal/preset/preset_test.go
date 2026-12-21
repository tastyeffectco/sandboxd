package preset

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The Next.js preset must not run a build check that poisons `next dev`:
// `next build` and `next dev` share the same .next/ dir, so a post-task
// `pnpm build` 500s the live dev server. build must be empty, and the web
// command must clean .next before starting dev (defends against a stale
// build carried in by a snapshot restore).
func TestNextjsPresetNoBuildPoisoning(t *testing.T) {
	p, ok := Get("nextjs")
	if !ok {
		t.Fatal("nextjs preset missing")
	}
	if strings.Contains(p.Manifest, "pnpm build") {
		t.Error("nextjs manifest still runs `pnpm build` — would poison next dev")
	}
	// build.command must be empty.
	if !strings.Contains(p.Manifest, "build:\n  command: \"\"") {
		t.Errorf("nextjs build.command should be empty:\n%s", p.Manifest)
	}
	if !strings.Contains(p.Manifest, "rm -rf .next") {
		t.Error("nextjs web command should `rm -rf .next` before dev")
	}
	// The web process must restart after a task so an agent-run `next build`
	// can't leave the live `next dev` poisoned.
	if !strings.Contains(p.Manifest, "restart_after_task: true") {
		t.Error("nextjs preset should set web.restart_after_task: true")
	}
}

// node-express bounces the web process after each task (Node has no live reload).
func TestNodeExpressRestartsAfterTask(t *testing.T) {
	p, _ := Get("node-express")
	if !strings.Contains(p.Manifest, "restart_after_task: true") {
		t.Errorf("node-express web should set restart_after_task: true:\n%s", p.Manifest)
	}
}

// worker preset ships an editable worker.sh and restarts the worker after each
// task so code edits take effect without a manual restart.
func TestWorkerPresetRestartsAfterTask(t *testing.T) {
	p, _ := Get("worker")
	if p.Template != "worker-standard" {
		t.Errorf("worker preset should use the worker-standard template, got %q", p.Template)
	}
	if !strings.Contains(p.Manifest, "bash worker.sh") {
		t.Error("worker preset should run an editable script (bash worker.sh)")
	}
	if !strings.Contains(p.Manifest, "restart_after_task: true") {
		t.Error("worker preset should set restart_after_task: true on the worker")
	}
}

// Reload-by-restart is opt-in: React/Vite and FastAPI must NOT restart after a
// task (Vite + uvicorn --reload handle live reload), and Next.js keeps its
// restart behavior unchanged.
func TestRestartAfterTaskScoping(t *testing.T) {
	for _, id := range []string{"react-vite", "fastapi", "expo"} {
		p, _ := Get(id)
		if strings.Contains(p.Manifest, "restart_after_task") {
			t.Errorf("%s must not use restart_after_task (has live reload):\n%s", id, p.Manifest)
		}
	}
	if nx, _ := Get("nextjs"); !strings.Contains(nx.Manifest, "restart_after_task: true") {
		t.Error("nextjs should still set restart_after_task: true (unchanged)")
	}
}

// FastAPI preset serves on 3000 (the preview port) with --reload, keeps
// /health, and never falls back to a Node build.
func TestFastapiPreset(t *testing.T) {
	p, ok := Get("fastapi")
	if !ok {
		t.Fatal("fastapi preset missing")
	}
	if !strings.Contains(p.Manifest, "port: 3000") {
		t.Errorf("fastapi web.port should be 3000:\n%s", p.Manifest)
	}
	if !strings.Contains(p.Manifest, "--port 3000") {
		t.Error("uvicorn should bind --port 3000 (public preview routes to 3000)")
	}
	if !strings.Contains(p.Manifest, "--reload") {
		t.Error("uvicorn should run with --reload so post-task edits are picked up")
	}
	if !strings.Contains(p.Manifest, `health_path: "/health"`) {
		t.Error("fastapi health_path should be /health")
	}
	if strings.Contains(p.Manifest, "pnpm build") {
		t.Error("fastapi must not fall back to pnpm build")
	}
	if !strings.Contains(p.Manifest, "build:\n  command: \"\"") {
		t.Error("fastapi build should be explicitly skipped")
	}
	if strings.Contains(p.Manifest, "port: 8000") || strings.Contains(p.Manifest, "--port 8000") {
		t.Error("fastapi must not reference the old 8000 port")
	}
}

// Templates that install dependencies ship a .gitignore so dependencies and
// build output don't become checkpoint noise or get pushed (the workspace git
// repo relies on the committed .gitignore).
func TestTemplatesIgnoreDependencies(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	// .../control-plane/internal/preset/preset_test.go -> repo root is 3 up.
	repo := filepath.Join(filepath.Dir(thisFile), "..", "..", "..")
	for template, entries := range map[string][]string{
		"nextjs-standard":       {"node_modules", ".next", "out", ".env", ".env.local"},
		"react-standard":        {"node_modules", "dist", ".vite", ".env"},
		"node-express-standard": {"node_modules", ".env"},
		"fastapi-standard":      {".venv", "__pycache__", ".env"},
		"expo-standard":         {"node_modules", ".expo", "dist", ".env"},
	} {
		data, err := os.ReadFile(filepath.Join(repo, "image", "templates", template, ".gitignore"))
		if err != nil {
			t.Errorf("%s .gitignore missing: %v", template, err)
			continue
		}
		lines := strings.Fields(string(data))
		for _, want := range entries {
			if !slices.Contains(lines, want) {
				t.Errorf("%s .gitignore missing %q", template, want)
			}
		}
	}
}

// Every preset's starter files ship in the image (image/templates/<name>), and
// a preset with a web process serves it on port 3000, the port the preview
// routes to. A renamed template or another port would break new apps silently.
func TestPresetsShipTemplatesAndServePort3000(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	repo := filepath.Join(filepath.Dir(thisFile), "..", "..", "..")
	for _, p := range List() {
		if p.Template != "" {
			if fi, err := os.Stat(filepath.Join(repo, "image", "templates", p.Template)); err != nil || !fi.IsDir() {
				t.Errorf("%s: template %q not in image/templates", p.ID, p.Template)
			}
		}
		if strings.Contains(p.Manifest, "\nweb:") && !strings.Contains(p.Manifest, "port: 3000") {
			t.Errorf("%s: web process must serve port 3000", p.ID)
		}
	}
}

// The Expo preset serves the web preview and the Expo Go manifest on port 3000,
// keeps Metro's file watching on (no CI=1, which turns reloads off), and runs a
// build check that writes only to /tmp so it can't disturb the dev server.
func TestExpoPreset(t *testing.T) {
	p, ok := Get("expo")
	if !ok {
		t.Fatal("expo preset missing")
	}
	if p.Template != "expo-standard" || p.Label != "Mobile app (Expo)" {
		t.Errorf("expo preset: template %q label %q", p.Template, p.Label)
	}
	for _, want := range []string{
		"[ -x node_modules/.bin/expo ] || pnpm install;",
		"expo start --web --port 3000",
		"EXPO_NO_TELEMETRY=1",
		"port: 3000",
		`health_path: "/"`,
		"expo export --platform web --output-dir /tmp/",
	} {
		if !strings.Contains(p.Manifest, want) {
			t.Errorf("expo manifest missing %q:\n%s", want, p.Manifest)
		}
	}
	if strings.Contains(p.Manifest, "CI=1") {
		t.Error("expo manifest must not set CI=1: Metro then stops watching files")
	}
	listed := false
	for _, q := range List() {
		listed = listed || q.ID == "expo"
	}
	if !listed {
		t.Error("expo preset not listed")
	}
}

// The Expo template needs a flat node_modules for Metro, a lockfile for a
// reproducible install, and a brief for the coding agents.
func TestExpoTemplateFiles(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "image", "templates", "expo-standard")
	npmrc, err := os.ReadFile(filepath.Join(dir, ".npmrc"))
	if err != nil || !strings.Contains(string(npmrc), "node-linker=hoisted") {
		t.Errorf(".npmrc must set node-linker=hoisted (err=%v)", err)
	}
	agents, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md missing: %v", err)
	}
	for _, want := range []string{"npx expo install", "Expo Go", "port 3000", "web preview"} {
		if !strings.Contains(string(agents), want) {
			t.Errorf("AGENTS.md should mention %q", want)
		}
	}
	for _, f := range []string{"pnpm-lock.yaml", "package.json", "app.json", "src/app/index.tsx", "src/app/_layout.tsx"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s missing: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err == nil {
		t.Error("node_modules must not ship in the template")
	}
}
