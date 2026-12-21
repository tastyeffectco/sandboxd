package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/loopback"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/secrets"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

func TestAppRuntimeEnvCombinesVaultGrantsAndRuntimeConfig(t *testing.T) {
	s, appID := newConfigTestServer(t)
	ctx := context.Background()
	app, _ := s.Store.GetApp(ctx, appID)

	seal := func(id, name, value string) *store.VaultItem {
		v := &store.VaultItem{ID: id, OwnerToken: cfgTenant, Name: name}
		if err := s.sealVaultValue(v, value); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.CreateVaultItem(ctx, v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	granted := seal("v1", "OPENAI_API_KEY", "sk-vault")
	seal("v2", "NOT_GRANTED", "hidden")
	shadowed := seal("v3", "SHARED_NAME", "from-vault")
	_ = s.Store.SetVaultGrants(ctx, granted.ID, []store.VaultGrant{{PrincipalKind: "app", PrincipalID: appID}})
	_ = s.Store.SetVaultGrants(ctx, shadowed.ID, []store.VaultGrant{{PrincipalKind: "app", PrincipalID: appID}})

	cfg := func(key, value, policy string, sensitive bool) {
		c := &store.AppConfig{ID: newULID(), AppID: appID, Key: key, Sensitive: sensitive, AccessPolicy: policy}
		if err := s.encodeConfigValue(c, value); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.CreateAppConfig(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	cfg("DB_PASSWORD", "db-secret", "runtime_access", true)
	cfg("PUBLIC_URL", "https://x", "both", false)
	cfg("INTERNAL_ONLY", "nope", "control_plane_only", true)
	cfg("AGENT_ONLY", "nope", "agent_access", false)
	cfg("SHARED_NAME", "from-config", "runtime_access", false)
	cfg("bad key", "nope", "runtime_access", false)

	env, err := s.appRuntimeEnv(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"OPENAI_API_KEY": "sk-vault", "DB_PASSWORD": "db-secret", "PUBLIC_URL": "https://x", "SHARED_NAME": "from-config"}
	if len(env) != len(want) {
		t.Fatalf("env = %v, want %v", env, want)
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("env[%s] = %q, want %q", k, env[k], v)
		}
	}
}

// envRuntimed stands in for a sandbox's runtimed on its workspace socket and
// records the environments it was given.
type envRuntimed struct {
	mu   sync.Mutex
	envs []map[string]string
}

func (f *envRuntimed) serve(t *testing.T, sock string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{}) })
	mux.HandleFunc("PUT /env", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Env map[string]string `json:"env"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.envs = append(f.envs, req.Env)
		f.mu.Unlock()
		writeJSON(w, 200, map[string]any{"changed": true})
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
}

func (f *envRuntimed) last(t *testing.T) map[string]string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		f.mu.Lock()
		n := len(f.envs)
		var last map[string]string
		if n > 0 {
			last = f.envs[n-1]
		}
		f.mu.Unlock()
		if n > 0 {
			return last
		}
	}
	t.Fatal("runtimed never received an environment")
	return nil
}

func (f *envRuntimed) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.envs)
}

// Allowing an item for an app pushes it to the app's running workspace;
// revoking it pushes an environment without it.
func TestVaultAccessPushesTheAppEnvironment(t *testing.T) {
	// A file-backed store: the push runs in a goroutine, and with an
	// in-memory database a second pooled connection is its own empty database.
	st, err := store.Open(context.Background(), "file:"+filepath.Join(t.TempDir(), "vault.db")+"?_fk=1", "../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cipher, err := secrets.Load("", filepath.Join(t.TempDir(), "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Secrets: cipher, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	const appID = "01APPVAULT00000000000000001"
	ctx := context.Background()
	if err := st.CreateApp(ctx, &store.App{ID: appID, OwnerToken: cfgTenant, Name: "App"}); err != nil {
		t.Fatal(err)
	}
	s.Loopback = &loopback.Manager{Root: t.TempDir()}
	const sbID = "01SANDBOX00000000000000001"
	rt := &envRuntimed{}
	rt.serve(t, s.runtimeSocket(sbID))
	if err := s.Store.Create(ctx, &store.Sandbox{ID: sbID, Status: "running", Image: "img", MemoryHigh: "4G",
		AppID: sql.NullString{String: appID, Valid: true}}); err != nil {
		t.Fatal(err)
	}

	if w := vaultDo(s, "POST", `{"name":"API_KEY","value":"k-1"}`, cfgTenant, ""); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := vaultDo(s, "PUT", `{"apps":["`+appID+`"],"agents":[]}`, cfgTenant, "API_KEY"); w.Code != 200 {
		t.Fatalf("access: %d %s", w.Code, w.Body)
	}
	if env := rt.last(t); env["API_KEY"] != "k-1" {
		t.Fatalf("env after allow: %v", env)
	}
	before := rt.count()
	vaultDo(s, "PATCH", `{"value":"k-2"}`, cfgTenant, "API_KEY")
	waitUntil(t, func() bool { return rt.count() > before })
	if env := rt.last(t); env["API_KEY"] != "k-2" {
		t.Fatalf("env after new value: %v", env)
	}
	before = rt.count()
	if w := vaultDo(s, "PUT", `{"apps":[],"agents":[]}`, cfgTenant, "API_KEY"); w.Code != 200 {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	waitUntil(t, func() bool { return rt.count() > before })
	if env := rt.last(t); len(env) != 0 {
		t.Fatalf("env after revoke: %v", env)
	}

	// A fresh sandbox gets its environment as soon as runtimed answers.
	vaultDo(s, "PUT", `{"apps":["`+appID+`"],"agents":[]}`, cfgTenant, "API_KEY")
	waitUntil(t, func() bool { return rt.last(t)["API_KEY"] == "k-2" })
	before = rt.count()
	sb, _ := s.Store.Get(ctx, sbID)
	s.PushRuntimeEnvWhenReady(sb)
	waitUntil(t, func() bool { return rt.count() > before })
	if env := rt.last(t); env["API_KEY"] != "k-2" {
		t.Fatalf("env after ready push: %v", env)
	}
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("condition not met in time")
}
