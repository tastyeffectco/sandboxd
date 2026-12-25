package modelprovider

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/secrets"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

func testService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(root, "db.sqlite"), "../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cipher, err := secrets.Load("", filepath.Join(root, "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(st, cipher)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.transport.CloseIdleConnections)
	return s, st
}

func TestCredentialsAndCapabilityLifecycle(t *testing.T) {
	s, st := testService(t)
	ctx := context.Background()
	key := "a-secret-that-must-stay-on-the-control-plane"
	in := Input{Name: "Local gateway", Protocol: OpenAI, BaseURL: "http://localhost:1234/v1",
		Models: []Model{{ID: "team/model:latest"}}, APIKey: &key}
	c, err := s.Save(ctx, "", in)
	if err != nil {
		t.Fatal(err)
	}
	row, err := st.GetModelProvider(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), key) || strings.Contains(row.ConfigJSON, key) ||
		strings.Contains(string(row.KeyCiphertext), key) || len(row.KeyNonce) == 0 {
		t.Fatal("key was not encrypted/redacted")
	}
	conn, err := s.Connection(ctx, c.ID, "", "http://proxy:9100", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if conn.Model.ID != "team/model:latest" || strings.Contains(conn.Token, key) {
		t.Fatal("incorrect task configuration")
	}
	g, err := s.verify(conn.Token)
	if err != nil || g.Model != conn.Model.ID {
		t.Fatal("capability could not be verified", err)
	}
	if _, err := s.verify(conn.Token + "tampered"); err == nil {
		t.Fatal("accepted tampered capability")
	}
	if _, err := s.Connection(ctx, c.ID, "other", "http://proxy:9100", time.Minute); err == nil {
		t.Fatal("accepted unconfigured model")
	}
	in.APIKey = nil
	c, err = s.Save(ctx, c.ID, in)
	if err != nil || !c.HasAPIKey {
		t.Fatal("update lost stored key", err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/providers/"+c.ID+"/v1/chat/completions", strings.NewReader(`{"model":"team/model:latest"}`))
	r.Header.Set("Authorization", "Bearer "+conn.Token)
	s.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("old capability survived update: %d", w.Code)
	}
	empty := ""
	in.APIKey = &empty
	c, err = s.Save(ctx, c.ID, in)
	if err != nil || c.HasAPIKey {
		t.Fatal("could not remove key", err)
	}
	conn, err = s.Connection(ctx, c.ID, "", "http://proxy:9100", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("POST", "/providers/"+c.ID+"/v1/chat/completions", strings.NewReader(`{"model":"team/model:latest"}`))
	r.Header.Set("Authorization", "Bearer "+conn.Token)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("capability survived deletion: %d", w.Code)
	}
}

func TestProxyProtocolsAndBoundaries(t *testing.T) {
	for _, protocol := range []string{OpenAI, Anthropic} {
		t.Run(protocol, func(t *testing.T) {
			s, _ := testService(t)
			key := "upstream-only-secret"
			requests := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				wantPath := "/gateway/v1/chat/completions"
				if protocol == Anthropic {
					wantPath = "/gateway/v1/messages"
				}
				if r.URL.Path != wantPath {
					t.Errorf("path=%s", r.URL.Path)
				}
				if r.Header.Get("Cookie") != "" || r.Header.Get("X-Forwarded-Host") != "" {
					t.Error("forwarded client headers")
				}
				if protocol == OpenAI && r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("missing upstream auth")
				}
				if protocol == Anthropic && (r.Header.Get("X-Api-Key") != key || r.Header.Get("Authorization") != "") {
					t.Error("bad anthropic auth")
				}
				body, _ := io.ReadAll(r.Body)
				if strings.Contains(string(body), "other-model") {
					t.Error("duplicate JSON model was forwarded")
				}
				w.Header().Set("Set-Cookie", key)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: {\"text\":\"hello\"}\n\n")
			}))
			defer upstream.Close()
			c, err := s.Save(context.Background(), "", Input{Name: "Gateway", Protocol: protocol, BaseURL: upstream.URL + "/gateway/v1", APIKey: &key, Models: []Model{{ID: "team/model"}}})
			if err != nil {
				t.Fatal(err)
			}
			conn, err := s.Connection(context.Background(), c.ID, "", "http://proxy", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			path := "/providers/" + c.ID + "/v1/chat/completions"
			if protocol == Anthropic {
				path = "/providers/" + c.ID + "/v1/messages"
			}
			call := func(path, body, token string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", path, strings.NewReader(body))
				r.Header.Set("Authorization", "Bearer "+token)
				r.Header.Set("Cookie", "private-client-cookie")
				r.Header.Set("X-Forwarded-Host", "evil.invalid")
				w := httptest.NewRecorder()
				s.ServeHTTP(w, r)
				return w
			}
			w := call(path, `{"model":"other-model","model":"team/model","messages":[],"stream":true}`, conn.Token)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "hello") || w.Header().Get("Set-Cookie") != "" {
				t.Fatalf("bad stream: %d %s", w.Code, w.Body.String())
			}
			for _, bad := range []struct{ path, body, token string }{
				{path, `{"model":"other"}`, conn.Token},
				{path, `{"model":"team/model","api_base":"http://evil.invalid"}`, conn.Token},
				{path + "?api_key=override", `{"model":"team/model"}`, conn.Token},
				{"/providers/other/v1/messages", `{"model":"team/model"}`, conn.Token},
				{path, `{"model":"team/model"}`, ""},
			} {
				if w := call(bad.path, bad.body, bad.token); w.Code < 400 {
					t.Fatalf("accepted invalid request: %+v", bad)
				}
			}
			if requests != 1 {
				t.Fatalf("invalid request reached upstream: %d", requests)
			}
			// Agents send their model family's reasoning switch (OpenClaw sends
			// DeepSeek's thinking and Qwen's chat_template_kwargs, Hermes sends
			// reasoning_effort); those are inference fields and pass.
			if protocol == OpenAI {
				for _, body := range []string{
					`{"model":"team/model","thinking":{"type":"enabled"}}`,
					`{"model":"team/model","reasoning":{"effort":"low"},"reasoning_effort":"low"}`,
					`{"model":"team/model","chat_template_kwargs":{"enable_thinking":false},"enable_thinking":false}`,
				} {
					if w := call(path, body, conn.Token); w.Code != 200 {
						t.Fatalf("rejected reasoning field %s: %d %s", body, w.Code, w.Body.String())
					}
				}
			}
		})
	}
}

func TestProxyErrorsDoNotLeakCredentialsOrRedirect(t *testing.T) {
	s, _ := testService(t)
	key := "secret-from-upstream-error"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://evil.invalid/"+key)
		w.WriteHeader(307)
		io.WriteString(w, key)
	}))
	defer upstream.Close()
	c, err := s.Save(context.Background(), "", Input{Name: "Bad gateway", Protocol: OpenAI, BaseURL: upstream.URL, APIKey: &key, Models: []Model{{ID: "model"}}})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.Connection(context.Background(), c.ID, "", "http://proxy", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/providers/"+c.ID+"/v1/chat/completions", strings.NewReader(`{"model":"model"}`))
	r.Header.Set("Authorization", "Bearer "+conn.Token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 400 || strings.Contains(w.Body.String(), key) || w.Header().Get("Location") != "" {
		t.Fatal("redirect/error leaked", w)
	}
}

func TestEndpointValidation(t *testing.T) {
	for _, address := range []string{"http://169.254.169.254/v1", "http://100.100.100.200/v1", "http://[fe80::1]/v1", "http://0.0.0.0/v1", "http://user:secret@localhost/v1", "https://host/v1?key=secret", "file:///tmp/secret", "http://[::]/v1", "http://224.0.0.1/v1"} {
		in := Input{Name: "test", Protocol: OpenAI, BaseURL: address, Models: []Model{{ID: "model"}}}
		if validate(&in) == nil {
			t.Errorf("accepted %s", address)
		}
	}
	for _, address := range []string{"http://127.0.0.1:11434/v1", "http://[::1]:1234/v1", "http://192.168.1.10:8000/v1", "https://gateway.example/prefix/v1"} {
		in := Input{Name: "test", Protocol: Anthropic, BaseURL: address, Models: []Model{{ID: "model"}}}
		if err := validate(&in); err != nil {
			t.Errorf("rejected %s: %v", address, err)
		}
	}
	for _, address := range []string{"169.254.169.254:80", "[fe80::1]:80", "100.100.100.200:80"} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		conn, err := safeDial(ctx, "tcp", address)
		cancel()
		if err == nil {
			conn.Close()
			t.Errorf("dialed forbidden address %s", address)
		}
	}
	if !allowedIP(net.ParseIP("::ffff:127.0.0.1")) || allowedIP(net.ParseIP("::ffff:169.254.169.254")) {
		t.Fatal("incorrect mapped IPv4 handling")
	}
}

func TestCapabilityDeadlineCancelsUpstream(t *testing.T) {
	s, _ := testService(t)
	cancelled := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(cancelled)
	}))
	defer upstream.Close()
	c, err := s.Save(context.Background(), "", Input{Name: "Slow local model", Protocol: OpenAI,
		BaseURL: upstream.URL + "/v1", Models: []Model{{ID: "model"}}})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.Connection(context.Background(), c.ID, "", "http://proxy", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/providers/"+c.ID+"/v1/chat/completions", strings.NewReader(`{"model":"model","stream":true}`))
	r.Header.Set("Authorization", "Bearer "+conn.Token)
	s.ServeHTTP(httptest.NewRecorder(), r)
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("capability expiry did not cancel upstream inference")
	}
	if _, err := s.verify(conn.Token); err == nil {
		t.Fatal("expired capability remained usable")
	}
}

func TestProbeUsesSelectedModelAndRedactsUpstreamErrors(t *testing.T) {
	for _, protocol := range []string{OpenAI, Anthropic} {
		t.Run(protocol, func(t *testing.T) {
			s, _ := testService(t)
			key := "probe-secret"
			var reject atomic.Bool
			var requests atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				var payload struct {
					Model  string `json:"model"`
					Stream bool   `json:"stream"`
				}
				json.NewDecoder(r.Body).Decode(&payload)
				if payload.Model != "second/model" || payload.Stream {
					t.Error("probe did not use the selected model and non-streaming mode")
				}
				if reject.Load() {
					http.Error(w, key, http.StatusForbidden)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if protocol == Anthropic {
					if r.URL.Path != "/v1/messages" || r.Header.Get("X-Api-Key") != key {
						t.Error("incorrect Anthropic probe route/auth")
					}
					io.WriteString(w, `{"content":[{"type":"text","text":"OK"}]}`)
				} else {
					if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+key {
						t.Error("incorrect OpenAI probe route/auth")
					}
					io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`)
				}
			}))
			defer upstream.Close()
			c, err := s.Save(context.Background(), "", Input{Name: "Probe", Protocol: protocol,
				BaseURL: upstream.URL + "/v1", APIKey: &key, Models: []Model{{ID: "first/model"}, {ID: "second/model"}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Probe(context.Background(), c.ID, "second/model"); err != nil {
				t.Fatal(err)
			}
			reject.Store(true)
			if err := s.Probe(context.Background(), c.ID, "second/model"); err == nil || strings.Contains(err.Error(), key) {
				t.Fatal("probe leaked an upstream error or reported success")
			}
			if err := s.Probe(context.Background(), c.ID, "missing"); err == nil {
				t.Fatal("probe accepted an unknown model")
			}
			if requests.Load() != 2 {
				t.Fatalf("unexpected inference requests: %d", requests.Load())
			}
		})
	}
}

// A model that can't reason (Ollama's qwen2.5 refuses reasoning_effort with
// 400) still answers: the proxy retries once without the reasoning switches.
func TestProxyRetriesWithoutReasoningWhenRefused(t *testing.T) {
	s, _ := testService(t)
	var bodies []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		if strings.Contains(string(body), "reasoning_effort") {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"model does not support thinking"}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"hi"}}]}`)
	}))
	defer upstream.Close()
	c, err := s.Save(context.Background(), "", Input{Name: "Ollama", Protocol: OpenAI, BaseURL: upstream.URL + "/v1", Models: []Model{{ID: "qwen2.5:7b"}}})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.Connection(context.Background(), c.ID, "", "http://proxy", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	send := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/providers/"+c.ID+"/v1/chat/completions", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+conn.Token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	w := send(`{"model":"qwen2.5:7b","messages":[],"reasoning_effort":"medium","temperature":0.2}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hi") {
		t.Fatalf("not retried: %d %s", w.Code, w.Body.String())
	}
	if len(bodies) != 2 || strings.Contains(bodies[1], "reasoning_effort") || !strings.Contains(bodies[1], "temperature") {
		t.Fatalf("retry should drop only the reasoning switch: %q", bodies)
	}
	// Other refusals are not retried.
	bodies = nil
	if w := send(`{"model":"qwen2.5:7b","messages":[]}`); w.Code != 200 || len(bodies) != 1 {
		t.Fatalf("plain request: %d, %d calls", w.Code, len(bodies))
	}
}

// Ollama on Windows answers only on the PC itself by default: the test says
// how to let sandboxd reach it.
func TestProbeExplainsAnUnreachableOllama(t *testing.T) {
	s, _ := testService(t)
	if !isOllama("http://172.31.208.1:11434/v1") || isOllama("https://openrouter.ai/api/v1") {
		t.Fatal("isOllama")
	}
	c, err := s.Save(context.Background(), "", Input{Name: "Ollama", Protocol: OpenAI,
		BaseURL: "http://127.0.0.1:11434/v1", Models: []Model{{ID: "qwen3:4b"}}})
	if err != nil {
		t.Skip("this address is not accepted here: ", err)
	}
	if err := s.Probe(context.Background(), c.ID, ""); err == nil || !strings.Contains(err.Error(), "OLLAMA_HOST") {
		t.Fatalf("probe: %v", err)
	}
}

// Codex reaches an OpenAI-compatible connection (OpenRouter...) through the
// Responses API: the proxy forwards /responses with Codex's fields, keeps the
// same model and credential rules, and drops client metadata.
func TestProxyForwardsCodexResponsesRequests(t *testing.T) {
	s, _ := testService(t)
	key := "upstream-only-secret"
	var got map[string]any
	var path string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("missing upstream auth")
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: response.completed\ndata: {}\n\n")
	}))
	defer upstream.Close()
	c, err := s.Save(context.Background(), "", Input{Name: "OpenRouter", Protocol: OpenAI, BaseURL: upstream.URL + "/api/v1", APIKey: &key, Models: []Model{{ID: "deepseek/deepseek-v4.1-flash"}}})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.Connection(context.Background(), c.ID, "", "http://proxy", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, body string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+conn.Token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	codex := `{"model":"deepseek/deepseek-v4.1-flash","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}],` +
		`"tools":[],"tool_choice":"auto","parallel_tool_calls":true,"reasoning":{"effort":"medium"},"store":false,"stream":true,` +
		`"include":["reasoning.encrypted_content"],"prompt_cache_key":"t1","client_metadata":{"x":"y"}}`
	if code := call("/providers/"+c.ID+"/v1/responses", codex); code != 200 {
		t.Fatalf("codex request: %d", code)
	}
	if path != "/api/v1/responses" || got["input"] == nil || got["client_metadata"] != nil {
		t.Errorf("forwarded %s %v", path, got)
	}
	for _, bad := range []string{
		`{"model":"other","input":[]}`,
		`{"model":"deepseek/deepseek-v4.1-flash","input":[],"api_base":"http://evil.invalid"}`,
		`{"model":"deepseek/deepseek-v4.1-flash","input":[],"previous_response_id":"r1"}`,
	} {
		if code := call("/providers/"+c.ID+"/v1/responses", bad); code < 400 {
			t.Errorf("accepted %s", bad)
		}
	}
	if code := call("/providers/"+c.ID+"/v1/embeddings", `{"model":"deepseek/deepseek-v4.1-flash"}`); code < 400 {
		t.Error("accepted another operation")
	}
}

func TestProxyForwardsClaudeCodeMessagesRequests(t *testing.T) {
	s, _ := testService(t)
	key := "upstream-only-secret"
	var got map[string]any
	var path, query string
	var header http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query, header = r.URL.Path, r.URL.RawQuery, r.Header.Clone()
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_stop\ndata: {}\n\n")
	}))
	defer upstream.Close()
	// What Claude Code 2.1 sends with CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS=1.
	claude := `{"model":"deepseek/deepseek-v4-pro","messages":[{"role":"user","content":"hi"}],"system":[{"type":"text","text":"s"}],` +
		`"tools":[],"max_tokens":8192,"stream":true,"thinking":{"type":"adaptive"},"output_config":{"effort":"high"},` +
		`"metadata":{"user_id":"{\"device_id\":\"d\"}"}}`
	call := func(id, token, path, body string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("X-Api-Key", token)
		r.Header.Set("Anthropic-Beta", "claude-code-20250219")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}

	t.Run("anthropic format", func(t *testing.T) {
		c, err := s.Save(context.Background(), "", Input{Name: "DeepSeek", Protocol: Anthropic, BaseURL: upstream.URL + "/anthropic/v1", APIKey: &key, Models: []Model{{ID: "deepseek/deepseek-v4-pro"}}})
		if err != nil {
			t.Fatal(err)
		}
		conn, _ := s.Connection(context.Background(), c.ID, "", "http://proxy", time.Minute)
		if code := call(c.ID, conn.Token, "/providers/"+c.ID+"/v1/messages?beta=true", claude); code != 200 {
			t.Fatalf("claude request: %d", code)
		}
		if path != "/anthropic/v1/messages" || query != "beta=true" || header.Get("X-Api-Key") != key || header.Get("Authorization") != "" ||
			header.Get("Anthropic-Beta") != "claude-code-20250219" || got["metadata"] != nil || got["output_config"] == nil {
			t.Errorf("forwarded %s?%s %v %v", path, query, header, got)
		}
		if !s.ServesMessages(context.Background(), c.ID) {
			t.Error("an Anthropic connection serves Claude Code")
		}
	})

	t.Run("openrouter serves messages next to chat completions", func(t *testing.T) {
		defer func(old []string) { messagesHosts = old }(messagesHosts)
		messagesHosts = []string{"127.0.0.1"}
		c, err := s.Save(context.Background(), "", Input{Name: "OpenRouter", Protocol: OpenAI, BaseURL: upstream.URL + "/api/v1", APIKey: &key, Models: []Model{{ID: "deepseek/deepseek-v4-pro"}}})
		if err != nil {
			t.Fatal(err)
		}
		conn, _ := s.Connection(context.Background(), c.ID, "", "http://proxy", time.Minute)
		got = nil
		if code := call(c.ID, conn.Token, "/providers/"+c.ID+"/v1/messages?beta=true", claude); code != 200 {
			t.Fatalf("claude request: %d", code)
		}
		if path != "/api/v1/messages" || header.Get("Authorization") != "Bearer "+key || header.Get("X-Api-Key") != "" || got["metadata"] != nil {
			t.Errorf("forwarded %s %v %v", path, header, got)
		}
		if !s.ServesMessages(context.Background(), c.ID) {
			t.Error("OpenRouter serves Claude Code")
		}
		// Chat Completions still work, and Messages-only fields are refused there.
		if code := call(c.ID, conn.Token, "/providers/"+c.ID+"/v1/chat/completions", `{"model":"deepseek/deepseek-v4-pro","messages":[]}`); code != 200 {
			t.Errorf("chat completions: %d", code)
		}
		if code := call(c.ID, conn.Token, "/providers/"+c.ID+"/v1/chat/completions", `{"model":"deepseek/deepseek-v4-pro","messages":[],"output_config":{}}`); code < 400 {
			t.Error("accepted a Messages field on Chat Completions")
		}
	})

	t.Run("other OpenAI-compatible servers do not", func(t *testing.T) {
		c, err := s.Save(context.Background(), "", Input{Name: "Ollama", Protocol: OpenAI, BaseURL: upstream.URL + "/v1", Models: []Model{{ID: "qwen"}}})
		if err != nil {
			t.Fatal(err)
		}
		conn, _ := s.Connection(context.Background(), c.ID, "", "http://proxy", time.Minute)
		if code := call(c.ID, conn.Token, "/providers/"+c.ID+"/v1/messages", `{"model":"qwen","messages":[]}`); code < 400 {
			t.Error("forwarded Messages to a Chat Completions server")
		}
		if s.ServesMessages(context.Background(), c.ID) {
			t.Error("a plain OpenAI-compatible server does not serve Claude Code")
		}
	})
}
