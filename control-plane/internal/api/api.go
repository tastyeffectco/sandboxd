// Package api wires the HTTP handlers. Auth is enforced by the
// internal/auth middleware, applied around this mux in main.go.
package api

import (
	"bufio"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/activity"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/agentauth"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/audit"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/auth"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/dictation"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/docker"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/egress"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/events"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/idlock"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/instancecfg"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/loopback"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/metrics"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/modelprovider"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/secrets"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/snapshot"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/telemetry"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/upgrade"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/wake"
)

// Server bundles the collaborators the handlers need.
type Server struct {
	// agentCfg remembers the sandboxd address each agent's config trusts.
	agentCfg     agentConfigs
	agentNotes   agentNotes
	modelTrouble modelTroubles
	agentLocks   agentLocks
	// assistants: each person's sandboxd agent workspace and its chosen AI.
	assistants assistantRegistry
	// turns are the agents' replies being written right now.
	turns          agentTurns
	ModelProviders *modelprovider.Service
	Store          *store.Store
	Docker         *docker.Client
	// Upgrade runs in-place upgrades via a detached upgrader container
	// (POST /v1/upgrade). nil = feature unavailable (returns 409 with CLI hint).
	Upgrade       *upgrade.Manager
	Loopback      *loopback.Manager
	Log           *slog.Logger
	PreviewDomain string
	Image         string

	// OSS docker-native knobs (see cmd/sandboxd/main.go for env wiring):
	//   Network           — shared docker network sandboxes join so Traefik
	//                        can route to them (e.g. sandboxd_net).
	//   PreviewEntrypoint — Traefik entrypoint on preview routers ("web"
	//                        plain HTTP by default, "websecure" for TLS).
	//   PreviewTLS        — emit tls=true on preview routers (needs a cert in
	//                        Traefik's default store; off by default).
	//   SetMemoryHigh     — write cgroup v2 memory.high after start. Needs
	//                        host cgroup access; off by default in the
	//                        portable build (the --memory ceiling still applies).
	Network           string
	Userns            string
	Runtime           string
	DNSResolvConf     string
	PreviewEntrypoint string
	PreviewTLS        bool
	// PreviewURLScheme forces the scheme of generated preview URLs ("http" or
	// "https") independently of PreviewTLS — for sandboxd behind something
	// else that terminates TLS (Cloudflare Tunnel, Caddy, a reverse tunnel):
	// Traefik keeps serving plain HTTP, but the console must hand out https://
	// URLs or it cannot iframe previews (mixed content). Empty = derive from
	// PreviewTLS, exactly the previous behaviour.
	PreviewURLScheme string
	// PublicHTTPPort is the HOST-facing port that preview/console URLs are
	// reached on (the host side of Traefik's published port). previewURL
	// appends it unless it's the default for the scheme (80 for http, 443
	// for https), so on a shared host with HTTP_PORT=18080 the API returns
	// a reachable ":18080" URL instead of a bare :80 one. Empty = default.
	PublicHTTPPort string
	SetMemoryHigh  bool
	// PreviewHostStyle / PreviewHostTag lay out preview, console and API
	// hostnames under PreviewDomain (PREVIEW_HOST_STYLE / PREVIEW_HOST_TAG,
	// see package previewhost). Empty style = nested, today's layout.
	PreviewHostStyle string
	PreviewHostTag   string

	// GitPush runs the host-side git read+push ops (B2). Nil in production →
	// the handler uses the real gitimport.Runner; tests inject a fake.
	GitPush pushRunner

	// GitExec runs in-sandbox git (status/diff/commit) via docker exec. Nil in
	// production → the handler uses s.Docker; tests inject a fake execer.
	GitExec sandboxExecer

	// AgentCfg is the in-memory cache of the platform's agent
	// configuration (model + AGENTS.md) — the source of truth for
	// what each sandbox's coding agent uses. Reads are lock-free
	// (atomic.Pointer); writes via PUT /v1/agent-config bump a
	// monotonic Version so the per-task rewrite path refreshes each
	// sandbox's on-workspace files exactly once after a change.

	// TemplatesDir is the host directory holding prebuilt golden
	// template .img files for the fast-cold-start path. Empty
	// disables the optional `template` field on POST /sandbox.
	TemplatesDir string

	// LibraryRoot is the host directory holding user-created snapshot
	// images —
	// /var/lib/sandboxd/library/<snapshot_id>.img. Independent of
	// _snapshots/ (the Phase 7 auto-snapshot tree) so the retention
	// pruner and per-sandbox purge never touch templates. Empty disables
	// the /v1/snapshots endpoints (503).
	LibraryRoot string

	// AgentRoot holds each agent's state directory (<data>/agents). Empty
	// disables agents.
	AgentRoot string

	// inner is the router behind the auth middleware; agent tools call /v1
	// routes through it as the agent's owner.
	inner http.Handler

	// LLMTxtPath is the host file served at the public, tokenless
	// GET /llm.txt (the API contract for integrators). Empty → 404.
	LLMTxtPath string

	// Secrets encrypts sensitive app_config values at rest (Slice 1 of
	// app config/secrets). nil-safe: sensitive config writes return 503
	// when unset, but main.go always configures it.
	Secrets *secrets.Cipher

	// Phase 5 additions — nil-safe so existing tests that build a
	// Server without these still work.
	Inflight     *activity.InflightExec
	Wake         *wake.Handler
	Admit        wake.AdmitConfig
	KeepaliveMax time.Duration

	// Phase 6 — egress policy hook. nil-safe.
	Egress *egress.Manager

	// Phase 7 — snapshot/restore subsystem + the shared per-id lock.
	// nil-safe: the snapshot endpoints return 503 if Snapshot is nil.
	Snapshot *snapshot.Manager
	Locks    *idlock.Registry

	// Phase 8 — service-token auth, audit log, preview-token gate.
	// All nil-safe: a Server built without these behaves like the
	// Phase 7 server (the auth middleware is applied separately in
	// main.go around this mux).
	Auth                *auth.Middleware
	Audit               *audit.Logger
	Events              *events.Recorder // Phase 5 — durable app_events timeline
	SnapshotsRoot       string           // per-sandbox purge of _snapshots/<id>/
	ForwardAuthDenyMode string           // "redirect" (default) | "meta-refresh"

	// Phase 8A — static, safe instance metadata for GET /v1/settings.
	// Populated in main; contains no secrets.
	Instance InstanceInfo

	// Update is the best-effort release checker (internal/telemetry). nil-safe:
	// when unset, GET /v1/settings simply reports update_available=false.
	Update *telemetry.Checker

	// Phase 8B — live, runtime-editable lifecycle tunables (idle/keepalive),
	// shared with the reaper. nil-safe: PATCH /v1/settings returns 503 when
	// unset, and the static KeepaliveMax is used as a fallback.
	Live *instancecfg.Live

	// Phase 10B A0 — host-side agent auth store (read-only here) + a lazy,
	// cached, best-effort "installed" probe. nil-safe.
	AgentAuth      *agentauth.Store
	agentProbeOnce sync.Once
	agentProbe     map[string]string                    // binary -> installed|not_installed (nil => unknown)
	agentProbeFn   func(image string) map[string]string // test override

	// Phase 10B — default agent for tasks that don't specify one. Does NOT
	// control credential mounting (every connected provider is mounted); an
	// explicit agent:"claude-code" task works regardless of this. Empty → opencode.
	DefaultAgent string

	// OpencodeModel, when set, is passed to opencode tasks as --model (e.g. an
	// OpenCode Zen model "opencode/claude-sonnet-4-5"). Empty → opencode's default.
	OpencodeModel string

	// OpencodeZenPath selects which OpenCode Zen endpoint opencode routes through
	// the proxy: "zen" (pay-as-you-go, full catalog) or "zengo" (the Zen "go"
	// subscription's models). Empty → runtimed's default ("zen").
	OpencodeZenPath string

	// AgentProxyURL is the in-network URL of the credential-injecting auth proxy
	// (see internal/authproxy). When set, claude-code runs proxy-side: the real
	// subscription credential is NOT mounted into the sandbox; instead the sandbox
	// gets this base URL + a dummy key, and the proxy injects the real bearer.
	// Empty → legacy behaviour (credential mounted into the sandbox).
	AgentProxyURL string

	// Dictation turns voice recordings into text locally (internal/dictation).
	// nil-safe: the dictation endpoints answer 501 and the settings
	// capability is false when unset or on an unsupported platform.
	Dictation *dictation.Manager
}

// agentAuthBaseMount is the in-container parent dir under which each connected
// provider's auth dir is bind-mounted, as /run/agent-auth/<provider>.
// Deliberately NOT under /home/sandbox (the workspace), so credentials never
// land in a workspace or a snapshot. runtimed picks the right one per task by
// the selected agent's name.
const agentAuthBaseMount = "/run/agent-auth"

// agentAuthMounts returns one -v spec per CONNECTED provider, mounting its auth
// dir at /run/agent-auth/<provider>. Empty when nothing is connected.
func (s *Server) agentAuthMounts() []string {
	if s.AgentAuth == nil {
		return nil
	}
	// When the auth proxy is enabled, NO agent credential is mounted into the
	// sandbox: every agent reaches its provider through the control-plane proxy,
	// which holds and injects the credential. The workspace can never read,
	// exfiltrate, or clobber any credential.
	if s.AgentProxyURL != "" {
		return nil
	}
	// Proxy disabled (fallback): mount each connected provider's auth dir.
	var vols []string
	for _, p := range agentauth.Providers() {
		if s.AgentAuth.Connected(p.ID) {
			vols = append(vols, s.AgentAuth.Dir(p.ID)+":"+agentAuthBaseMount+"/"+p.ID)
		}
	}
	return vols
}

// Handler returns the http.Handler ready for ListenAndServe.
// Wraps every route in the metric-recording middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /sandbox", s.observe("POST /sandbox", s.handleCreate))
	mux.HandleFunc("GET /sandboxes", s.observe("GET /sandboxes", s.handleList))
	mux.HandleFunc("GET /sandbox/{id}", s.observe("GET /sandbox/{id}", s.handleGet))
	mux.HandleFunc("DELETE /sandbox/{id}", s.observe("DELETE /sandbox/{id}", s.handleDelete))
	mux.HandleFunc("POST /sandbox/{id}/exec", s.observe("POST /sandbox/{id}/exec", s.handleExec))
	mux.HandleFunc("POST /sandbox/{id}/keepalive", s.observe("POST /sandbox/{id}/keepalive", s.handleKeepalive))
	mux.HandleFunc("POST /wake/{id}", s.observe("POST /wake/{id}", s.handleWakeJSON))
	mux.HandleFunc("POST /sandbox/{id}/snapshots", s.observe("POST /sandbox/{id}/snapshots", s.handleSnapshotTake))
	mux.HandleFunc("GET /sandbox/{id}/snapshots", s.observe("GET /sandbox/{id}/snapshots", s.handleSnapshotList))
	mux.HandleFunc("POST /sandbox/{id}/restore", s.observe("POST /sandbox/{id}/restore", s.handleSnapshotRestore))
	mux.HandleFunc("GET /llm.txt", s.observe("GET /llm.txt", s.handleLLMTxt))
	mux.HandleFunc("GET /healthz", s.observe("GET /healthz", s.handleHealthz))
	mux.HandleFunc("GET /version", s.observe("GET /version", s.handleVersion))
	mux.HandleFunc("GET /readyz", s.observe("GET /readyz", s.handleReadyz))
	mux.Handle("GET /metrics", promhttp.HandlerFor(metrics.Registry, promhttp.HandlerOpts{}))

	// Phase 8 — external identity, purge, and preview-auth endpoints.
	mux.HandleFunc("POST /sandbox/{id}/claim", s.observe("POST /sandbox/{id}/claim", s.handleClaim))
	mux.HandleFunc("POST /sandbox/{id}/purge", s.observe("POST /sandbox/{id}/purge", s.handlePurgeSandbox))
	mux.HandleFunc("POST /external-users/{external_user_id}/purge", s.observe("POST /external-users/{id}/purge", s.handlePurgeExternalUser))
	mux.HandleFunc("POST /external-projects/{external_project_id}/purge", s.observe("POST /external-projects/{id}/purge", s.handlePurgeExternalProject))
	mux.HandleFunc("GET /preview-auth", s.observe("GET /preview-auth", s.handlePreviewAuth))
	mux.HandleFunc("GET /forward-auth", s.observe("GET /forward-auth", s.handleForwardAuth))

	// Public v1 API — a narrow
	// translation layer over the internal machinery + runtimed.
	mux.HandleFunc("POST /v1/sandboxes", s.observe("POST /v1/sandboxes", s.v1CreateSandbox))
	mux.HandleFunc("GET /v1/sandboxes/{id}", s.observe("GET /v1/sandboxes/{id}", s.v1GetSandbox))
	mux.HandleFunc("POST /v1/sandboxes/{id}/stop", s.observe("POST /v1/sandboxes/{id}/stop", s.v1StopSandbox))
	mux.HandleFunc("POST /v1/sandboxes/{id}/start", s.observe("POST /v1/sandboxes/{id}/start", s.v1StartSandbox))
	mux.HandleFunc("DELETE /v1/sandboxes/{id}", s.observe("DELETE /v1/sandboxes/{id}", s.v1DeleteSandbox))
	mux.HandleFunc("POST /v1/sandboxes/{id}/tasks", s.observe("POST /v1/sandboxes/{id}/tasks", s.v1SubmitTask))
	for _, route := range []string{"GET /v1/sandboxes/{id}/claude-login", "POST /v1/sandboxes/{id}/claude-login",
		"DELETE /v1/sandboxes/{id}/claude-login", "POST /v1/sandboxes/{id}/claude-login/code"} {
		mux.HandleFunc(route, s.observe(route, s.v1ClaudeLogin))
	}
	mux.HandleFunc("GET /v1/sandboxes/{id}/tasks", s.observe("GET /v1/sandboxes/{id}/tasks", s.v1ListTasks))
	mux.HandleFunc("GET /v1/sandboxes/{id}/tasks/{taskId}", s.observe("GET /v1/sandboxes/{id}/tasks/{taskId}", s.v1GetTask))
	mux.HandleFunc("POST /v1/sandboxes/{id}/tasks/{taskId}/revert", s.observe("POST /v1/sandboxes/{id}/tasks/{taskId}/revert", s.v1RevertTask))
	mux.HandleFunc("GET /v1/sandboxes/{id}/tasks/{taskId}/events", s.observe("GET /v1/sandboxes/{id}/tasks/{taskId}/events", s.v1TaskEvents))
	mux.HandleFunc("POST /v1/sandboxes/{id}/tasks/{taskId}/cancel", s.observe("POST /v1/sandboxes/{id}/tasks/{taskId}/cancel", s.v1CancelTask))
	mux.HandleFunc("GET /v1/sandboxes/{id}/files", s.observe("GET /v1/sandboxes/{id}/files", s.v1ListFiles))
	mux.HandleFunc("GET /v1/sandboxes/{id}/files/content", s.observe("GET /v1/sandboxes/{id}/files/content", s.v1FileContent))
	mux.HandleFunc("PUT /v1/sandboxes/{id}/files", s.observe("PUT /v1/sandboxes/{id}/files", s.v1PutFile))
	mux.HandleFunc("GET /v1/sandboxes/{id}/export", s.observe("GET /v1/sandboxes/{id}/export", s.v1Export))
	mux.HandleFunc("GET /v1/sandboxes/{id}/processes/{name}/logs", s.observe("GET /v1/sandboxes/{id}/processes/{name}/logs", s.v1ProcessLogs))
	mux.HandleFunc("GET /v1/sandboxes/{id}/terminal", s.observe("GET /v1/sandboxes/{id}/terminal", s.v1Terminal))

	// Durable apps above sandboxes (Phase 1).
	mux.HandleFunc("GET /v1/settings", s.observe("GET /v1/settings", s.v1GetSettings))
	mux.HandleFunc("PATCH /v1/settings", s.observe("PATCH /v1/settings", s.v1PatchSettings))
	mux.HandleFunc("GET /v1/model-providers", s.observe("GET /v1/model-providers", s.v1ListModelProviders))
	mux.HandleFunc("POST /v1/model-providers", s.observe("POST /v1/model-providers", s.v1SaveModelProvider))
	mux.HandleFunc("PUT /v1/model-providers/{id}", s.observe("PUT /v1/model-providers/{id}", s.v1SaveModelProvider))
	mux.HandleFunc("DELETE /v1/model-providers/{id}", s.observe("DELETE /v1/model-providers/{id}", s.v1DeleteModelProvider))
	mux.HandleFunc("POST /v1/model-providers/{id}/test", s.observe("POST /v1/model-providers/{id}/test", s.v1TestModelProvider))
	mux.HandleFunc("GET /v1/agents", s.observe("GET /v1/agents", s.v1ListAgents))
	mux.HandleFunc("GET /v1/agents/{provider}/models", s.observe("GET /v1/agents/{provider}/models", s.v1AgentModels))
	mux.HandleFunc("POST /v1/agents/{provider}/import", s.observe("POST /v1/agents/{provider}/import", s.v1AgentImport))
	mux.HandleFunc("POST /v1/agents/{provider}/api-key", s.observe("POST /v1/agents/{provider}/api-key", s.v1AgentAPIKey))
	mux.HandleFunc("POST /v1/agents/{provider}/disconnect", s.observe("POST /v1/agents/{provider}/disconnect", s.v1AgentDisconnect))
	mux.HandleFunc("GET /v1/presets", s.observe("GET /v1/presets", s.v1ListPresets))
	mux.HandleFunc("GET /v1/dictation", s.observe("GET /v1/dictation", s.v1GetDictation))
	mux.HandleFunc("POST /v1/dictation/prepare", s.observe("POST /v1/dictation/prepare", s.v1PrepareDictation))
	mux.HandleFunc("POST /v1/transcribe", s.observe("POST /v1/transcribe", s.v1Transcribe))
	mux.HandleFunc("POST /v1/git-credentials", s.observe("POST /v1/git-credentials", s.v1CreateGitCredential))
	mux.HandleFunc("GET /v1/git-credentials", s.observe("GET /v1/git-credentials", s.v1ListGitCredentials))
	mux.HandleFunc("DELETE /v1/git-credentials/{id}", s.observe("DELETE /v1/git-credentials/{id}", s.v1DeleteGitCredential))

	// Console auth — the control plane is the login authority. status/login/setup
	// are exempt from the auth middleware (see internal/auth/middleware.go).
	mux.HandleFunc("GET /v1/upgrade", s.observe("GET /v1/upgrade", s.v1UpgradeStatus))
	mux.HandleFunc("POST /v1/upgrade", s.observe("POST /v1/upgrade", s.v1UpgradeStart))
	mux.HandleFunc("GET /v1/auth/status", s.observe("GET /v1/auth/status", s.v1AuthStatus))
	mux.HandleFunc("POST /v1/auth/setup", s.observe("POST /v1/auth/setup", s.v1AuthSetup))
	mux.HandleFunc("POST /v1/auth/login", s.observe("POST /v1/auth/login", s.v1AuthLogin))
	mux.HandleFunc("POST /v1/auth/logout", s.observe("POST /v1/auth/logout", s.v1AuthLogout))
	mux.HandleFunc("POST /v1/auth/password", s.observe("POST /v1/auth/password", s.v1AuthPassword))
	mux.HandleFunc("DELETE /v1/auth/password", s.observe("DELETE /v1/auth/password", s.v1AuthPasswordReset))
	mux.HandleFunc("GET /v1/api-keys", s.observe("GET /v1/api-keys", s.v1ListAPIKeys))
	mux.HandleFunc("POST /v1/api-keys", s.observe("POST /v1/api-keys", s.v1CreateAPIKey))
	mux.HandleFunc("DELETE /v1/api-keys/{id}", s.observe("DELETE /v1/api-keys/{id}", s.v1DeleteAPIKey))
	mux.HandleFunc("POST /v1/apps", s.observe("POST /v1/apps", s.v1CreateApp))
	mux.HandleFunc("GET /v1/agent-catalog", s.observe("GET /v1/agent-catalog", s.v1ListAgentCatalog))
	mux.HandleFunc("GET /v1/assistant", s.observe("GET /v1/assistant", s.v1GetAssistant))
	mux.HandleFunc("POST /v1/assistant", s.observe("POST /v1/assistant", s.v1EnsureAssistant))
	mux.HandleFunc("GET /v1/agent-instances", s.observe("GET /v1/agent-instances", s.v1ListAgentInstances))
	mux.HandleFunc("POST /v1/agent-instances", s.observe("POST /v1/agent-instances", s.v1CreateAgentInstance))
	mux.HandleFunc("GET /v1/agent-instances/{id}", s.observe("GET /v1/agent-instances/{id}", s.v1GetAgentInstance))
	mux.HandleFunc("DELETE /v1/agent-instances/{id}", s.observe("DELETE /v1/agent-instances/{id}", s.v1DeleteAgentInstance))
	mux.HandleFunc("PATCH /v1/agent-instances/{id}", s.observe("PATCH /v1/agent-instances/{id}", s.v1UpdateAgentInstance))
	mux.HandleFunc("POST /v1/agent-instances/{id}/start", s.observe("POST /v1/agent-instances/{id}/start", s.v1StartAgentInstance))
	mux.HandleFunc("POST /v1/agent-instances/{id}/stop", s.observe("POST /v1/agent-instances/{id}/stop", s.v1StopAgentInstance))
	mux.HandleFunc("POST /v1/agent-instances/{id}/chat", s.observe("POST /v1/agent-instances/{id}/chat", s.v1AgentChat))
	mux.HandleFunc("GET /v1/agent-instances/{id}/messages", s.observe("GET /v1/agent-instances/{id}/messages", s.v1ListAgentMessages))
	mux.HandleFunc("POST /v1/agent-instances/{id}/messages", s.observe("POST /v1/agent-instances/{id}/messages", s.v1SendAgentMessage))
	mux.HandleFunc("POST /v1/agent-instances/{id}/messages/stop", s.observe("POST /v1/agent-instances/{id}/messages/stop", s.v1StopAgentMessage))
	mux.HandleFunc("DELETE /v1/agent-instances/{id}/messages", s.observe("DELETE /v1/agent-instances/{id}/messages", s.v1ClearAgentMessages))
	mux.HandleFunc("POST /v1/agent-instances/{id}/files", s.observe("POST /v1/agent-instances/{id}/files", s.v1UploadAgentFile))
	mux.HandleFunc("GET /v1/agent-instances/{id}/files/{file}", s.observe("GET /v1/agent-instances/{id}/files/{file}", s.v1GetAgentFile))
	// The agent's own app: pages and its WebSocket (GET), and its forms (POST).
	mux.HandleFunc("GET /v1/agent-instances/{id}/ui/{path...}", s.observe("GET /v1/agent-instances/{id}/ui/{path...}", s.v1AgentUI))
	mux.HandleFunc("POST /v1/agent-instances/{id}/ui/{path...}", s.observe("POST /v1/agent-instances/{id}/ui/{path...}", s.v1AgentUI))
	// Agents' apps also save settings and remove things (Hermes's dashboard).
	mux.HandleFunc("PUT /v1/agent-instances/{id}/ui/{path...}", s.observe("PUT /v1/agent-instances/{id}/ui/{path...}", s.v1AgentUI))
	mux.HandleFunc("PATCH /v1/agent-instances/{id}/ui/{path...}", s.observe("PATCH /v1/agent-instances/{id}/ui/{path...}", s.v1AgentUI))
	mux.HandleFunc("DELETE /v1/agent-instances/{id}/ui/{path...}", s.observe("DELETE /v1/agent-instances/{id}/ui/{path...}", s.v1AgentUI))
	mux.HandleFunc("GET /v1/apps", s.observe("GET /v1/apps", s.v1ListApps))
	mux.HandleFunc("GET /v1/apps/{id}", s.observe("GET /v1/apps/{id}", s.v1GetApp))
	mux.HandleFunc("PATCH /v1/apps/{id}", s.observe("PATCH /v1/apps/{id}", s.v1PatchApp))
	mux.HandleFunc("DELETE /v1/apps/{id}", s.observe("DELETE /v1/apps/{id}", s.v1DeleteApp))
	mux.HandleFunc("POST /v1/apps/{id}/sandbox", s.observe("POST /v1/apps/{id}/sandbox", s.v1CreateAppSandbox))
	mux.HandleFunc("GET /v1/apps/{id}/snapshots", s.observe("GET /v1/apps/{id}/snapshots", s.v1ListAppSnapshots))
	mux.HandleFunc("POST /v1/apps/{id}/restore", s.observe("POST /v1/apps/{id}/restore", s.v1RestoreApp))
	mux.HandleFunc("POST /v1/apps/{id}/fork", s.observe("POST /v1/apps/{id}/fork", s.v1ForkApp))
	mux.HandleFunc("GET /v1/apps/{id}/events", s.observe("GET /v1/apps/{id}/events", s.v1ListAppEvents))
	mux.HandleFunc("GET /v1/tasks/{id}/events", s.observe("GET /v1/tasks/{id}/events", s.v1ListTaskEvents))
	mux.HandleFunc("POST /v1/apps/{id}/config", s.observe("POST /v1/apps/{id}/config", s.v1CreateAppConfig))
	mux.HandleFunc("GET /v1/apps/{id}/runtime-inspect", s.observe("GET /v1/apps/{id}/runtime-inspect", s.v1RuntimeInspect))
	mux.HandleFunc("POST /v1/runtime/manifest/validate", s.observe("POST /v1/runtime/manifest/validate", s.v1ValidateManifest))
	mux.HandleFunc("GET /v1/runtime/recipes", s.observe("GET /v1/runtime/recipes", s.v1RuntimeRecipes))
	mux.HandleFunc("GET /v1/apps/{id}/runtime/manifest", s.observe("GET /v1/apps/{id}/runtime/manifest", s.v1AppManifest))
	mux.HandleFunc("GET /v1/apps/{id}/git/status", s.observe("GET /v1/apps/{id}/git/status", s.v1GitStatus))
	mux.HandleFunc("GET /v1/apps/{id}/git/diff", s.observe("GET /v1/apps/{id}/git/diff", s.v1GitDiff))
	mux.HandleFunc("POST /v1/apps/{id}/git/commit", s.observe("POST /v1/apps/{id}/git/commit", s.v1GitCommit))
	mux.HandleFunc("POST /v1/apps/{id}/git/push", s.observe("POST /v1/apps/{id}/git/push", s.v1GitPush))
	mux.HandleFunc("GET /v1/apps/{id}/config", s.observe("GET /v1/apps/{id}/config", s.v1ListAppConfig))
	mux.HandleFunc("PATCH /v1/apps/{id}/config/{key}", s.observe("PATCH /v1/apps/{id}/config/{key}", s.v1PatchAppConfig))
	mux.HandleFunc("DELETE /v1/apps/{id}/config/{key}", s.observe("DELETE /v1/apps/{id}/config/{key}", s.v1DeleteAppConfig))

	// The Vault: passwords and keys, used only where the person allows it.
	mux.HandleFunc("GET /v1/vault", s.observe("GET /v1/vault", s.v1ListVault))
	mux.HandleFunc("POST /v1/vault", s.observe("POST /v1/vault", s.v1CreateVaultItem))
	mux.HandleFunc("PATCH /v1/vault/{name}", s.observe("PATCH /v1/vault/{name}", s.v1PatchVaultItem))
	mux.HandleFunc("DELETE /v1/vault/{name}", s.observe("DELETE /v1/vault/{name}", s.v1DeleteVaultItem))
	mux.HandleFunc("PUT /v1/vault/{name}/access", s.observe("PUT /v1/vault/{name}/access", s.v1SetVaultAccess))

	// Snapshots-as-templates.
	mux.HandleFunc("POST /v1/snapshots", s.observe("POST /v1/snapshots", s.v1CreateSnapshot))
	mux.HandleFunc("GET /v1/snapshots", s.observe("GET /v1/snapshots", s.v1ListSnapshots))
	mux.HandleFunc("GET /v1/snapshots/{id}", s.observe("GET /v1/snapshots/{id}", s.v1GetSnapshot))
	mux.HandleFunc("DELETE /v1/snapshots/{id}", s.observe("DELETE /v1/snapshots/{id}", s.v1DeleteSnapshot))

	s.inner = mux
	return mux
}

// observe records request count + duration per endpoint+method.
// (Logging middleware in the logging package wraps this from main.go.)
func (s *Server) observe(endpoint string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		h(sw, r)
		metrics.APIDuration.WithLabelValues(endpoint, r.Method).Observe(time.Since(start).Seconds())
		metrics.APIRequests.WithLabelValues(endpoint, r.Method, statusBucket(sw.status)).Inc()
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Flush forwards to the wrapped writer's flusher. Without it this
// wrapper hides http.Flusher from streaming handlers (SSE task
// events), so Go buffers the whole response and the client receives
// every event in one burst at the end. See internal/api/v1_tasks.go.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack forwards to the wrapped writer so a WebSocket upgrade (the in-sandbox
// terminal) can take over the connection. Without it this wrapper hides
// http.Hijacker and the upgrade fails.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := w.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, errors.New("ResponseWriter does not support hijacking")
}

func statusBucket(code int) string {
	switch {
	case code >= 500:
		return "5xx"
	case code >= 400:
		return "4xx"
	case code >= 300:
		return "3xx"
	case code >= 200:
		return "2xx"
	default:
		return "1xx"
	}
}
