package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/modelconfig"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/runtime"
)

// agentSpec is the input to an agent adapter run.
type agentSpec struct {
	stateDir string // runtime state outside the app workspace
	provider *modelconfig.Connection
	workDir  string
	prompt   string
	model    string // per-task model (agent CLI --model); empty = agent default
	env      map[string]string
	rawLog   io.Writer // the agent's own diagnostics (stderr)
	// systemPrompt is the rendered platform briefing (agentprompt.Render). Each
	// adapter delivers it in its own supported way (claude: --append-system-prompt;
	// opencode/codex: a preamble on the user prompt). Empty = inject nothing.
	systemPrompt string
	// cont continues the sandbox's most recent agent session instead of starting
	// fresh (claude --continue, opencode --continue, codex `exec resume --last`).
	// Each sandbox is one workspace, so "most recent" is naturally per-sandbox.
	cont bool
	// freeTier runs OpenCode on its built-in provider (see StartTaskRequest.FreeTier).
	freeTier bool
	// claudeSignIn runs Claude Code on the workspace's own login (see
	// StartTaskRequest.ClaudeSignIn).
	claudeSignIn bool
}

// agent is the coding-agent adapter boundary shared by OpenCode, Pi, Claude
// Code and Codex. Model gateway selection is supplied separately.
type agent interface {
	name() string
	run(ctx context.Context, spec agentSpec, emit eventSink) (finalMessage string, usage runtime.TokenUsage, err error)
}

// opencodeAgent drives `opencode run --format json`.
type opencodeAgent struct{ log *slog.Logger }

func (o *opencodeAgent) name() string { return "opencode" }

// opencodeEvent is the envelope of one `opencode run --format json`
// output line. Only the fields runtimed maps are declared; the schema
// is otherwise treated as opaque (provider behaviour is best-effort).
type opencodeEvent struct {
	Type string `json:"type"`
	Part struct {
		ID    string `json:"id"`
		Type  string `json:"type"`
		Text  string `json:"text"`
		Tool  string `json:"tool"` // tool name on a "tool" part: edit, write, bash, glob…
		State struct {
			Status string          `json:"status"` // pending | running | completed | error
			Input  json.RawMessage `json:"input"`  // tool args — shape varies per tool
		} `json:"state"`
		// step-finish parts carry per-step token accounting.
		Tokens struct {
			Input     int `json:"input"`
			Output    int `json:"output"`
			Reasoning int `json:"reasoning"`
			Cache     struct {
				Read  int `json:"read"`
				Write int `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
		Cost float64 `json:"cost"`
	} `json:"part"`
	// Error is present on top-level `{"type":"error", ...}` lines. The
	// API-side error shape is `{name, data:{message, statusCode}}`;
	// opencode also emits other error shapes. Capturing both Name and
	// Data.Message handles the observed cases.
	Error *struct {
		Name string `json:"name"`
		Data struct {
			Message    string `json:"message"`
			StatusCode int    `json:"statusCode"`
		} `json:"data"`
	} `json:"error,omitempty"`
}

// opencodeParseResult is the outcome of consuming an opencode stdout
// stream. Pulled out for unit testing without spawning opencode.
type opencodeParseResult struct {
	FinalMessage string
	Usage        runtime.TokenUsage
	SawText      bool // any text part observed (real model output)
	SawTool      bool // any tool part observed (real model output)
	APIErr       string
}

// parseOpencodeStream consumes NDJSON from r, dispatches canonical
// events through emit, and returns a structured summary. Pure — no
// process management — so it's exercisable from tests with a string
// reader.
func parseOpencodeStream(r io.Reader, emit eventSink) opencodeParseResult {
	var pr opencodeParseResult
	parts := map[string]string{}
	var order []string
	seenTool := map[string]bool{}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var ev opencodeEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue // best-effort: skip lines we cannot parse
		}
		switch {
		case ev.Type == "error":
			// opencode reported a structured error. Capture the first
			// one's message so the agent.run caller can classify the
			// task as failed; also emit as a canonical `message` event
			// with role=agent_error so SSE consumers see it.
			msg := "agent error (no message)"
			if ev.Error != nil {
				switch {
				case ev.Error.Data.Message != "":
					msg = ev.Error.Data.Message
				case ev.Error.Name != "":
					msg = ev.Error.Name
				}
			}
			if pr.APIErr == "" {
				pr.APIErr = msg
			}
			emit(runtime.EventMessage, map[string]any{"role": "agent_error", "text": msg})

		case ev.Type == "text" && ev.Part.Text != "":
			pr.SawText = true
			text := ev.Part.Text
			if _, seen := parts[ev.Part.ID]; !seen {
				// A new part is a new message (before or after a tool
				// step): start a paragraph unless the last one ended with
				// a space, so readers never see "done.Next".
				if len(order) > 0 && needsBreak(parts[order[len(order)-1]]) {
					text = "\n\n" + text
				}
				order = append(order, ev.Part.ID)
			}
			parts[ev.Part.ID] = ev.Part.Text
			emit(runtime.EventMessage, map[string]any{"role": "agent", "text": text})

		case ev.Part.Type == "tool" && ev.Part.Tool != "":
			// A coding-agent sub-step — the live progress feed. Emitted
			// as structured, language-neutral data (a tool name + a
			// path/identifier); the consumer localises the wording.
			// Deduped per (part, status) so a status transition emits
			// at most once.
			pr.SawTool = true
			key := ev.Part.ID + "|" + ev.Part.State.Status
			if !seenTool[key] {
				seenTool[key] = true
				emit(runtime.EventTool, map[string]any{
					"name":   ev.Part.Tool,
					"status": ev.Part.State.Status,
					"path":   toolTarget(ev.Part.State.Input),
				})
			}

		case ev.Part.Type == "step-finish":
			// Per-step token accounting — summed across the session.
			tk := ev.Part.Tokens
			pr.Usage.Input += tk.Input
			pr.Usage.Output += tk.Output
			pr.Usage.Reasoning += tk.Reasoning
			pr.Usage.CacheRead += tk.Cache.Read
			pr.Usage.CacheWrite += tk.Cache.Write
			pr.Usage.Cost += ev.Part.Cost
		}
	}
	pr.Usage.Total = pr.Usage.Input + pr.Usage.Output + pr.Usage.Reasoning +
		pr.Usage.CacheRead + pr.Usage.CacheWrite

	var b strings.Builder
	for i, id := range order {
		if i > 0 && needsBreak(parts[order[i-1]]) {
			b.WriteString("\n\n")
		}
		b.WriteString(parts[id])
	}
	pr.FinalMessage = b.String()
	return pr
}

// needsBreak reports whether text after this part would run into it.
func needsBreak(prev string) bool {
	if prev == "" {
		return false
	}
	switch prev[len(prev)-1] {
	case ' ', '\n', '\t':
		return false
	}
	return true
}

// toolTarget pulls the most user-meaningful argument out of a tool
// call's input — a file path, a glob, or a command — for the live
// progress feed. It is language-neutral by design (a path/identifier,
// not prose): the consumer localises the verb around it.
func toolTarget(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var in struct {
		FilePath  string `json:"filePath"`
		FilePathS string `json:"file_path"` // claude tools use snake_case
		Path      string `json:"path"`
		File      string `json:"file"`
		Pattern   string `json:"pattern"`
		Command   string `json:"command"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	t := in.FilePath
	for _, c := range []string{in.FilePathS, in.Path, in.File, in.Pattern, in.Command} {
		if t == "" {
			t = c
		}
	}
	if len(t) > 200 {
		t = t[:200]
	}
	return t
}

// defaultProxyModel is used only when the proxy is on but no model was picked;
// glm-5 is present in both the "zen" (pay-as-you-go) and "zengo" (subscription)
// catalogs, so it routes on either path.
const defaultProxyModel = "glm-5"

// zenUpstream is the proxy <upstream> segment opencode's Zen gateway routes
// through: "zen" (pay-as-you-go, full model catalog) or "zengo" (the Zen "go"
// subscription's included models). Set SANDBOXD_OPENCODE_ZEN_PATH to choose;
// defaults to "zen".
func zenUpstream() string {
	if p := os.Getenv("SANDBOXD_OPENCODE_ZEN_PATH"); p == "zengo" || p == "zen" {
		return p
	}
	return "zen"
}

// minimaxModels is the set of MiniMax text models routed to a direct MiniMax
// OpenAI-compatible upstream instead of the OpenCode Zen path. These model ids
// are passed verbatim to the proxy, which injects the connected MiniMax API
// key and forwards to api.minimax.io/v1 (or api.minimaxi.com/v1 for the China
// region). Context window, pricing, input modality, cache, and thinking
// metadata for these models are documented in docs/agent-auth.md.
var minimaxModels = map[string]bool{
	"MiniMax-M4":         true,
	"MiniMax-M3.1-Flash": true,
	"MiniMax-M3":         true,
	"MiniMax-M2.7":       true, // Preserve explicit legacy model requests.
}

// minimaxUpstream returns the proxy <upstream> segment for a MiniMax model:
// the global OpenAI-compatible endpoint by default, or the China endpoint when
// SANDBOXD_MINIMAX_REGION=cn_zh. (The Anthropic-compatible MiniMax endpoints
// are reachable when an agent sends Anthropic-shaped traffic to the matching
// minimax-anthropic[|-cn] upstream; opencode uses the OpenAI-compatible one.)
func minimaxUpstream() string {
	if r := os.Getenv("SANDBOXD_MINIMAX_REGION"); r == "cn_zh" {
		return "minimax-cn"
	}
	return "minimax"
}

// opencodeUpstream picks the proxy <upstream> segment for a given bare model id:
// a MiniMax model routes to its direct MiniMax upstream; anything else keeps the
// existing Zen path (zen | zengo via SANDBOXD_OPENCODE_ZEN_PATH).
func opencodeUpstream(id string) string {
	if minimaxModels[id] {
		return minimaxUpstream()
	}
	return zenUpstream()
}

// ipBaseURL rewrites a base URL's host to its resolved IP. opencode's Bun
// runtime rejects a bare single-label hostname (e.g. "sandboxd") in a provider
// baseURL with "fetch() URL is invalid", so we hand it an IP literal instead.
func ipBaseURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if host := u.Hostname(); net.ParseIP(host) == nil {
		if ips, err := net.LookupHost(host); err == nil && len(ips) > 0 {
			if port := u.Port(); port != "" {
				u.Host = net.JoinHostPort(ips[0], port)
			} else {
				u.Host = ips[0]
			}
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// opencodeGateway picks how OpenCode reaches its model and returns (OPENCODE_CONFIG
// path, --model). A configured connection and connected accounts go through the
// credential proxy. The free tier uses OpenCode's built-in provider directly:
// Zen serves free models only to OpenCode's own client, and there is no
// credential to protect. An empty model keeps the caller's.
func opencodeGateway(spec agentSpec, model string) (string, string, error) {
	switch {
	case spec.provider != nil:
		return writeOpencodeConnection(spec.provider)
	case spec.freeTier:
		id := model
		if i := strings.LastIndex(id, "/"); i >= 0 {
			id = id[i+1:]
		}
		if id == "" {
			return "", "", nil
		}
		return "", "opencode/" + id, nil
	default:
		return writeOpencodeProxyConfig(model)
	}
}

// opencodeEnv is the agent environment for an OpenCode run. On the free tier
// OpenCode talks to Zen itself, so the proxy's dummy key must not reach it: Zen
// rejects it as an invalid credential instead of serving the free model.
func opencodeEnv(spec agentSpec) []string {
	env := agentEnv("opencode", spec.env)
	if !spec.freeTier {
		return env
	}
	kept := env[:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "OPENCODE_API_KEY=") {
			kept = append(kept, kv)
		}
	}
	return kept
}

// writeOpencodeProxyConfig writes an OPENCODE_CONFIG that routes opencode through
// the credential-injecting proxy, and returns (config path, model id to pass to
// --model). It defines ONE custom openai-compatible provider ("proxy") pointing
// at the proxy's `opencode/<upstream>` endpoint with a DUMMY key; the proxy holds
// the real credential and injects it on the wire, so nothing secret lands in the
// sandbox. The requested model is exposed as `proxy/<id>`.
//
// The <upstream> segment is chosen from the model id: MiniMax models
// (including MiniMax-M4 and the M3 family) use a direct OpenAI-compatible
// upstream (the China region is selected with SANDBOXD_MINIMAX_REGION=cn_zh);
// every other model keeps the existing Zen path (zen | zengo).
//
// Returns ("","",nil) when no proxy is configured — the caller then falls back to
// opencode's own auth/model handling.
func writeOpencodeProxyConfig(model string) (string, string, error) {
	proxy := strings.TrimRight(os.Getenv("RUNTIMED_ANTHROPIC_PROXY"), "/")
	if proxy == "" {
		return "", "", nil
	}
	base, err := ipBaseURL(proxy)
	if err != nil {
		return "", "", err
	}
	// Bare model id — strip any "provider/" prefix the caller passed.
	id := model
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	if id == "" {
		id = defaultProxyModel
	}
	cfg := map[string]any{
		"provider": map[string]any{
			"proxy": map[string]any{
				"npm":  "@ai-sdk/openai-compatible",
				"name": "proxy",
				"options": map[string]any{
					"baseURL": base + "/opencode/" + opencodeUpstream(id),
					"apiKey":  dummyKey,
				},
				"models": map[string]any{id: map[string]any{"name": id}},
			},
		},
	}
	f, err := os.CreateTemp("", "opencode-cfg-*.json")
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(cfg); err != nil {
		os.Remove(f.Name())
		return "", "", err
	}
	return f.Name(), "proxy/" + id, nil
}

func (o *opencodeAgent) run(ctx context.Context, spec agentSpec, emit eventSink) (string, runtime.TokenUsage, error) {
	var usage runtime.TokenUsage
	// Model precedence: per-task (spec.model) > global default (RUNTIMED_OPENCODE_MODEL)
	// > opencode's own configured default. Model is "provider/model" for opencode.
	model := spec.model
	if model == "" {
		model = os.Getenv("RUNTIMED_OPENCODE_MODEL")
	}
	// Route opencode through the credential-injecting proxy via an OPENCODE_CONFIG
	// file: a custom openai-compatible "proxy" provider carrying a dummy key (the
	// proxy injects the real one). When it applies, the model is rewritten to
	// `proxy/<id>` so the run uses that provider. No credential enters the sandbox.
	cfgPath, gatewayModel, cfgErr := opencodeGateway(spec, model)
	if cfgErr != nil {
		return "", usage, fmt.Errorf("configure opencode proxy: %w", cfgErr)
	}
	if cfgPath != "" {
		defer os.Remove(cfgPath)
	}
	if gatewayModel != "" {
		model = gatewayModel
	}
	// --print-logs: OpenCode reports some provider failures (a used-up free
	// tier) only in its log and then waits; on stderr runtimed can see them.
	args := []string{"run", "--format", "json", "--auto", "--pure", "--print-logs", "--log-level", "WARN"}
	if spec.workDir != "" {
		args = append(args, "--dir", spec.workDir)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if spec.cont {
		args = append(args, "--continue") // continue the last session
	}
	// opencode `run` has no system-prompt flag, so deliver the platform briefing
	// as a clearly-delimited preamble on the prompt — on a FRESH run only (on
	// --continue it's already in the session).
	prompt := spec.prompt
	if spec.systemPrompt != "" && !spec.cont {
		prompt = spec.systemPrompt + "\n\n---\n\n# Your task\n\n" + spec.prompt
	}
	args = append(args, "--", prompt)
	cmd := exec.Command("opencode", args...)
	cmd.Dir = spec.workDir
	// Phase 10B — scrub secret-shaped vars and point HOME at THIS agent's
	// mounted auth dir (/run/agent-auth/opencode), if any. Credentials come from
	// files under HOME, never from inherited container env.
	cmd.Env = opencodeEnv(spec)
	// OpenCode uses PWD during workspace discovery. Setting cmd.Dir alone does
	// not update an explicitly supplied environment inherited from runtimed.
	if spec.workDir != "" {
		cmd.Env = append(cmd.Env, "PWD="+spec.workDir)
	}
	if cfgPath != "" {
		cmd.Env = append(cmd.Env, "OPENCODE_CONFIG="+cfgPath)
		{
			dataDir := connectionSessionDir(spec, "opencode")
			if err := os.MkdirAll(dataDir, 0o700); err != nil {
				return "", usage, err
			}
			cmd.Env = append(cmd.Env, "XDG_DATA_HOME="+dataDir)
			if spec.provider != nil {
				cmd.Env = append(cmd.Env, "OPENCODE_DISABLE_MODELS_FETCH=true")
			}
		}
	}
	// Own process group so cancel/timeout kills the whole agent tree.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", usage, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", usage, err
	}
	if err := cmd.Start(); err != nil {
		return "", usage, fmt.Errorf("start opencode: %w", err)
	}
	pgid := cmd.Process.Pid

	// ctx cancellation (cancel or timeout) → kill the process group.
	finished := make(chan struct{})
	go func() {
		select {
		case <-finished:
		case <-ctx.Done():
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
			t := time.NewTimer(5 * time.Second)
			defer t.Stop()
			select {
			case <-finished:
			case <-t.C:
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
		}
	}()
	defer close(finished)

	// stderr → the per-task agent log, watched for failures OpenCode does not
	// end the run on: stop the agent and say why instead of waiting for the
	// task timeout.
	stderrDone := make(chan struct{})
	var fatal string
	go func() {
		defer close(stderrDone)
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			_, _ = io.WriteString(spec.rawLog, line+"\n")
			if msg := opencodeFatalLog(line); msg != "" && fatal == "" {
				fatal = msg
				_ = syscall.Kill(-pgid, syscall.SIGTERM)
			}
		}
	}()

	// Parse stdout (one JSON event per line) — pure function so it can
	// be unit-tested without spawning opencode.
	pr := parseOpencodeStream(stdout, emit)
	waitErr := cmd.Wait()
	<-stderrDone

	// Classification, in order of authority:
	//   1. ctx already errored (cancel / timeout) → caller decides; we
	//      return nil err and let the upper layer mark the task.
	//   2. opencode reported an error event → real failure regardless
	//      of exit code (it often exits 0 even after an auth failure;
	//      that was the original "succeeded with empty result" bug).
	//   3. process exited non-zero with a live ctx → real failure.
	//   4. exit 0 with NO text and NO tool events → opencode crashed
	//      silently or never produced output (`agent_no_output`). Catches
	//      the case where the error event shape changes underneath us.
	switch {
	case ctx.Err() != nil:
		return pr.FinalMessage, pr.Usage, nil
	case fatal != "":
		return pr.FinalMessage, pr.Usage, errors.New(fatal)
	case pr.APIErr != "":
		return pr.FinalMessage, pr.Usage, fmt.Errorf("agent error: %s", pr.APIErr)
	case waitErr != nil:
		return pr.FinalMessage, pr.Usage, fmt.Errorf("opencode exited: %w", waitErr)
	case !pr.SawText && !pr.SawTool:
		return pr.FinalMessage, pr.Usage,
			fmt.Errorf("agent produced no output (opencode exited 0 with zero events)")
	}
	return pr.FinalMessage, pr.Usage, nil
}

// opencodeFatalLog returns a plain-language reason when an OpenCode log line
// reports a failure it will not recover from on its own, or "".
func opencodeFatalLog(line string) string {
	if strings.Contains(line, "Free usage limit reached") {
		return "The free AI model has reached its usage limit for now. Try again later, or connect your own account in Settings to keep building."
	}
	return ""
}
