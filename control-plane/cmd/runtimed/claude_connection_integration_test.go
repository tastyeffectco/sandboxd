package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/modelprovider"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/secrets"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

// Claude Code on a model connection (DeepSeek, Kimi, OpenRouter...), end to
// end: the real Claude Code CLI started by runtimed's adapter, through the real
// connection proxy, to a local Anthropic Messages fixture that asks it to write
// a file. No paid provider or host credentials are used.
//
// SANDBOXD_TEST_REAL_AGENTS=1 go test ./cmd/runtimed -run TestRealClaudeConnection -v
func TestRealClaudeConnection(t *testing.T) {
	if os.Getenv("SANDBOXD_TEST_REAL_AGENTS") != "1" {
		t.Skip("set SANDBOXD_TEST_REAL_AGENTS=1 with Claude Code on PATH")
	}
	if out, err := exec.Command("claude", "--version").CombinedOutput(); err != nil || !strings.Contains(string(out), "Claude Code") {
		t.Fatalf("claude expected on PATH: %q %v", out, err)
	}
	root := t.TempDir()
	work := filepath.Join(root, "workspace")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	st, err := store.Open(context.Background(), filepath.Join(root, "test.sqlite"), "../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cipher, err := secrets.Load("", filepath.Join(root, "key"))
	if err != nil {
		t.Fatal(err)
	}
	service, err := modelprovider.New(st, cipher)
	if err != nil {
		t.Fatal(err)
	}
	key := "fixture-deepseek-key-must-never-enter-workspace"
	model := "deepseek-v4-pro"
	target := filepath.Join(work, "hello.txt")

	var mu sync.Mutex
	var problems []string
	requests := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]json.RawMessage
		json.Unmarshal(raw, &body)
		mu.Lock()
		requests++
		if r.URL.Path != "/anthropic/v1/messages" || r.Header.Get("X-Api-Key") != key || !strings.Contains(string(body["model"]), model) {
			problems = append(problems, fmt.Sprintf("upstream got %s key=%t model=%s", r.URL.Path, r.Header.Get("X-Api-Key") == key, body["model"]))
		}
		if body["metadata"] != nil {
			problems = append(problems, "metadata reached the provider")
		}
		mu.Unlock()
		block := map[string]any{"type": "tool_use", "id": "toolu_1", "name": "Write", "input": map[string]any{}}
		input := fmt.Sprintf(`{"file_path":%q,"content":"hi from the connection\n"}`, target)
		stop := "tool_use"
		if strings.Contains(string(body["messages"]), "tool_result") {
			block = map[string]any{"type": "text", "text": ""}
			stop = "end_turn"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		events := []map[string]any{
			{"type": "message_start", "message": map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": model,
				"content": []any{}, "stop_reason": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}},
			{"type": "content_block_start", "index": 0, "content_block": block},
		}
		if stop == "tool_use" {
			events = append(events, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": input}})
		} else {
			events = append(events, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "I wrote hello.txt."}})
		}
		events = append(events,
			map[string]any{"type": "content_block_stop", "index": 0},
			map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]any{"output_tokens": 5}},
			map[string]any{"type": "message_stop"},
		)
		for _, ev := range events {
			raw, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev["type"], raw)
		}
	}))
	defer upstream.Close()
	config, err := service.Save(context.Background(), "", modelprovider.Input{Name: "DeepSeek", Protocol: modelprovider.Anthropic,
		BaseURL: upstream.URL + "/anthropic/v1", APIKey: &key, Models: []modelprovider.Model{{ID: model, ContextWindow: 131072, MaxTokens: 8192}}})
	if err != nil {
		t.Fatal(err)
	}
	var proxyErrors bytes.Buffer
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		rec := &recordStatusWriter{ResponseWriter: w, status: 200}
		service.ServeHTTP(rec, r)
		if rec.status >= 400 {
			fmt.Fprintf(&proxyErrors, "%s %d %.300s\n", r.URL.Path, rec.status, body)
		}
	}))
	defer proxy.Close()
	connection, err := service.Connection(context.Background(), config.ID, model, proxy.URL, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := selectAgent("claude-code", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	final, _, err := ag.run(ctx, agentSpec{workDir: work, stateDir: filepath.Join(root, "runtime"), provider: connection,
		model: model, prompt: "Write hello.txt", claudeSignIn: true, rawLog: &log}, func(string, any) {})
	if err != nil {
		t.Fatalf("claude failed: %v\nstderr=%s\nproxy=%s", err, log.String(), proxyErrors.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(problems) > 0 || proxyErrors.Len() > 0 {
		t.Fatalf("problems: %v\nproxy=%s", problems, proxyErrors.String())
	}
	written, _ := os.ReadFile(target)
	if !strings.Contains(final, "hello.txt") || string(written) != "hi from the connection\n" || requests < 2 {
		t.Fatalf("final=%q file=%q requests=%d\nstderr=%s", final, written, requests, log.String())
	}
	// The real key stays in the control plane.
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.Contains(path, "sqlite") {
			if raw, _ := os.ReadFile(path); bytes.Contains(raw, []byte(key)) {
				t.Errorf("upstream key written to %s", path)
			}
		}
		return nil
	})
}
