package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/modelconfig"
)

type capturedEvent struct {
	typ  string
	data any
}

func collectSink() (eventSink, *[]capturedEvent) {
	var evs []capturedEvent
	return func(t string, d any) { evs = append(evs, capturedEvent{t, d}) }, &evs
}

func TestParseClaudeStreamSuccess(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"s"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Hello "},{"type":"tool_use","name":"Edit","input":{"file_path":"app.js"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"world"}]}}`,
		`{"type":"result","subtype":"success","result":"Hello world","is_error":false,"total_cost_usd":0.01,"usage":{"input_tokens":10,"output_tokens":5}}`,
	}, "\n")
	sink, evs := collectSink()
	pr := parseClaudeStream(strings.NewReader(stream), sink)

	if pr.FinalMessage != "Hello world" {
		t.Errorf("final = %q", pr.FinalMessage)
	}
	if !pr.SawText || !pr.SawTool {
		t.Errorf("sawText=%v sawTool=%v", pr.SawText, pr.SawTool)
	}
	if pr.APIErr != "" {
		t.Errorf("unexpected APIErr %q", pr.APIErr)
	}
	if pr.Usage.Input != 10 || pr.Usage.Output != 5 || pr.Usage.Total != 15 {
		t.Errorf("usage = %+v", pr.Usage)
	}
	if pr.Usage.Cost != 0.01 {
		t.Errorf("cost = %v", pr.Usage.Cost)
	}
	// events: 2 messages + 1 tool
	var msgs, tools int
	for _, e := range *evs {
		switch e.typ {
		case "message":
			msgs++
		case "tool":
			tools++
			if m, ok := e.data.(map[string]any); ok && m["path"] != "app.js" {
				t.Errorf("tool path = %v", m["path"])
			}
		}
	}
	if msgs != 2 || tools != 1 {
		t.Errorf("emitted msgs=%d tools=%d", msgs, tools)
	}
}

func TestParseClaudeStreamNotLoggedIn(t *testing.T) {
	// claude prints this (non-JSON) and exits 0 when unauthenticated.
	sink, _ := collectSink()
	pr := parseClaudeStream(strings.NewReader("Not logged in · Please run /login\n"), sink)
	if pr.APIErr == "" || !strings.Contains(pr.APIErr, "Not logged in") {
		t.Errorf("expected a Not-logged-in APIErr; got %q", pr.APIErr)
	}
	if pr.SawText || pr.SawTool {
		t.Error("should not have seen text/tool output")
	}
}

// Real claude 2.1.x output for an unauthenticated `-p … --output-format
// stream-json` run: the assistant turn carries a bare-string top-level
// `"error"`, and the result is subtype:"success" with is_error:true. The
// auth-error text must become the failure reason, NOT a normal agent message.
func TestParseClaudeStreamRealNotLoggedIn(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","apiKeySource":"none","claude_code_version":"2.1.177"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Not logged in · Please run /login"}]},"error":"authentication_failed"}`,
		`{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","total_cost_usd":0,"usage":{"input_tokens":0,"output_tokens":0}}`,
	}, "\n")
	sink, evs := collectSink()
	pr := parseClaudeStream(strings.NewReader(stream), sink)

	if !strings.Contains(pr.APIErr, "Not logged in") {
		t.Errorf("APIErr = %q; want the auth message", pr.APIErr)
	}
	if pr.SawText || pr.SawTool {
		t.Error("auth-error text must not count as real output")
	}
	for _, e := range *evs {
		if e.typ == "message" {
			t.Errorf("auth-error text must not be emitted as an agent message: %+v", e.data)
		}
	}
}

func TestParseClaudeStreamResultError(t *testing.T) {
	sink, _ := collectSink()
	pr := parseClaudeStream(strings.NewReader(
		`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"boom"}`+"\n"), sink)
	if pr.APIErr != "boom" {
		t.Errorf("APIErr = %q; want boom", pr.APIErr)
	}
}

func TestSelectAgentClaudeCode(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, name := range []string{"claude-code", "opencode", "codex"} {
		a, err := selectAgent(name, log)
		if err != nil || a.name() != name {
			t.Fatalf("selectAgent(%q) = %v, %v", name, a, err)
		}
	}
	if _, err := selectAgent("bogus", log); err == nil {
		t.Error("unknown agent should be unsupported")
	}
}

// Fake `claude` binary: proves run() execs the CLI, points it at the proxy with
// a DUMMY key (the real inherited secret is scrubbed), and parses the stream.
func TestClaudeAgentRunWithFakeBinary(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	// Emits a result whose text echoes $ANTHROPIC_API_KEY — so we can assert the
	// agent saw the dummy, never the real inherited key.
	script := "#!/bin/sh\n" +
		`printf '{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}]}}\n'` + "\n" +
		`printf '{"type":"result","subtype":"success","result":"key=%s","usage":{"input_tokens":1,"output_tokens":1}}\n' "$ANTHROPIC_API_KEY"` + "\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("RUNTIMED_ANTHROPIC_PROXY", "http://sandboxd:9100")
	// A real secret in the inherited env must NOT reach the agent.
	t.Setenv("ANTHROPIC_API_KEY", "sk-should-be-scrubbed")

	sink, _ := collectSink()
	a := &claudeCodeAgent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	final, usage, err := a.run(context.Background(),
		agentSpec{workDir: t.TempDir(), prompt: "do it", env: nil, rawLog: io.Discard}, sink)
	if err != nil {
		t.Fatalf("run err: %v", err)
	}
	if final != "key="+dummyKey {
		t.Errorf("agent saw key %q; want the dummy (real inherited key must be scrubbed)", final)
	}
	if usage.Total == 0 {
		t.Error("usage not parsed")
	}
}

// On a model connection, Claude Code talks to the connection proxy with the
// task's capability token: not the account proxy, not the project's Claude
// sign-in, and every model role is the connection's model.
func TestClaudeAgentRunOnConnection(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	script := "#!/bin/sh\n" +
		`env | sort > "$CLAUDE_FAKE_ENV"` + "\n" +
		`printf '%s\n' "$@" > "$CLAUDE_FAKE_ARGS"` + "\n" +
		`printf '{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}]}}\n'` + "\n" +
		`printf '{"type":"result","subtype":"success","result":"done","usage":{"input_tokens":1,"output_tokens":1}}\n'` + "\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("RUNTIMED_ANTHROPIC_PROXY", "http://127.0.0.1:9100")
	t.Setenv("ANTHROPIC_API_KEY", "sk-should-be-scrubbed")
	envFile, argsFile := filepath.Join(dir, "env"), filepath.Join(dir, "args")
	state := t.TempDir()
	a := &claudeCodeAgent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	sink, _ := collectSink()
	conn := &modelconfig.Connection{ID: "c1", Protocol: "anthropic-messages", BaseURL: "http://127.0.0.1:9100/providers/c1/v1",
		Token: "capability-token", Model: modelconfig.Model{ID: "moonshotai/kimi-k3", ContextWindow: 131072, MaxTokens: 8192}}
	_, _, err := a.run(context.Background(), agentSpec{workDir: t.TempDir(), stateDir: state, prompt: "do it", model: "opus",
		provider: conn, claudeSignIn: true, rawLog: io.Discard,
		env: map[string]string{"CLAUDE_FAKE_ENV": envFile, "CLAUDE_FAKE_ARGS": argsFile}}, sink)
	if err != nil {
		t.Fatalf("run err: %v (a connection must not ask for the project's Claude sign-in)", err)
	}
	rawEnv, _ := os.ReadFile(envFile)
	env := map[string]string{}
	for _, line := range strings.Split(string(rawEnv), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			env[k] = v
		}
	}
	want := map[string]string{
		"ANTHROPIC_BASE_URL": "http://127.0.0.1:9100/providers/c1", "ANTHROPIC_API_KEY": "capability-token",
		"ANTHROPIC_MODEL": "moonshotai/kimi-k3", "ANTHROPIC_DEFAULT_OPUS_MODEL": "moonshotai/kimi-k3",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "moonshotai/kimi-k3", "ANTHROPIC_DEFAULT_HAIKU_MODEL": "moonshotai/kimi-k3",
		"ANTHROPIC_SMALL_FAST_MODEL": "moonshotai/kimi-k3", "CLAUDE_CODE_SUBAGENT_MODEL": "moonshotai/kimi-k3",
		"CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS": "1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
		"CLAUDE_CODE_MAX_OUTPUT_TOKENS": "8192",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s=%q, want %q", k, env[k], v)
		}
	}
	if !strings.HasPrefix(env["CLAUDE_CONFIG_DIR"], state) {
		t.Errorf("conversation state should stay per connection and model, got %q", env["CLAUDE_CONFIG_DIR"])
	}
	args, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(args), "--model\nmoonshotai/kimi-k3\n") {
		t.Errorf("args %q should run the connection's model", args)
	}
}
