package modelprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// ServeHTTP only forwards inference requests for a signed connection/model.
// Sandboxes cannot choose an upstream URL, forward credentials, discover other
// connections, or use a deleted/updated connection's previous capability.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		token = r.Header.Get("X-Api-Key")
	}
	g, err := s.verify(token)
	if err != nil {
		http.Error(w, "invalid or expired provider capability", http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithDeadline(r.Context(), time.Unix(g.Expires, 0))
	defer cancel()
	r = r.WithContext(ctx)
	// Also bound a slow incoming request body; a derived context alone does not
	// interrupt reads from the server-side HTTP connection.
	_ = http.NewResponseController(w).SetReadDeadline(time.Unix(g.Expires, 0))
	row, err := s.store.GetModelProvider(r.Context(), g.Provider)
	if err != nil || row.Revision != g.Revision {
		http.Error(w, "provider connection changed; start a new task", http.StatusUnauthorized)
		return
	}
	var c Config
	if json.Unmarshal([]byte(row.ConfigJSON), &c) != nil {
		http.Error(w, "provider configuration unavailable", http.StatusServiceUnavailable)
		return
	}
	suffix := "/chat/completions"
	// Codex speaks only OpenAI's Responses API, which OpenAI-compatible
	// gateways such as OpenRouter also serve next to Chat Completions.
	responses := c.Protocol != Anthropic && r.URL.Path == "/providers/"+g.Provider+"/v1/responses"
	// Claude Code speaks only Anthropic's Messages API: Anthropic-format
	// connections, and OpenRouter, which serves it at the same base URL.
	messages := c.Protocol == Anthropic ||
		(SpeaksMessages(c.Protocol, c.BaseURL) && r.URL.Path == "/providers/"+g.Provider+"/v1/messages")
	switch {
	case messages:
		suffix = "/messages"
	case responses:
		suffix = "/responses"
	}
	allowedQuery := r.URL.RawQuery == "" || (messages && r.URL.RawQuery == "beta=true")
	if r.Method != http.MethodPost || r.URL.Path != "/providers/"+g.Provider+"/v1"+suffix ||
		!allowedQuery || r.URL.RawPath != "" {
		http.Error(w, "unsupported provider operation", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	if err != nil {
		http.Error(w, "inference request is too large", http.StatusRequestEntityTooLarge)
		return
	}
	var input map[string]json.RawMessage
	var model string
	if json.Unmarshal(body, &input) != nil || json.Unmarshal(input["model"], &model) != nil || model != g.Model {
		http.Error(w, "model does not match task capability", http.StatusForbidden)
		return
	}
	// Gateways may accept routing/credential overrides (e.g. LiteLLM api_base).
	// Permit inference fields only, and normalize duplicate JSON keys before
	// forwarding so the model check and upstream parser cannot disagree.
	fields := " model messages stream tools tool_choice temperature top_p "
	if responses {
		// Codex's request (0.162): input instead of messages. Client metadata
		// stays here; nothing else changes where the request goes.
		delete(input, "client_metadata")
		fields = " model input instructions stream tools tool_choice parallel_tool_calls reasoning store include " +
			"prompt_cache_key text max_output_tokens temperature top_p "
	} else if messages {
		// Claude Code (2.1) also sends metadata.user_id (a device and session
		// id): it stays here. output_config carries its effort setting.
		delete(input, "metadata")
		fields += " system max_tokens thinking top_k stop_sequences output_config "
	} else {
		// Reasoning switches differ per model family: OpenAI reasoning_effort,
		// OpenRouter reasoning, DeepSeek/Z.ai thinking, vLLM/Qwen
		// chat_template_kwargs and enable_thinking. None change where the
		// request goes or which credential it uses.
		fields += " stream_options max_tokens max_completion_tokens frequency_penalty presence_penalty stop seed response_format parallel_tool_calls reasoning_effort reasoning thinking chat_template_kwargs enable_thinking verbosity logprobs top_logprobs n store prompt_cache_key "
	}
	allowedFields := make(map[string]bool)
	for _, field := range strings.Fields(fields) {
		allowedFields[field] = true
	}
	for field := range input {
		if !allowedFields[field] {
			http.Error(w, "unsupported inference field", http.StatusBadRequest)
			return
		}
	}
	body, err = json.Marshal(input)
	if err != nil {
		http.Error(w, "invalid inference request", http.StatusBadRequest)
		return
	}
	// Agents ask every model to reason, and some models refuse that (Ollama:
	// "qwen2.5 does not support thinking"). Such a refusal is retried once
	// without the reasoning switches instead of failing the agent.
	var plain []byte
	if !messages {
		trimmed := make(map[string]json.RawMessage, len(input))
		for field, value := range input {
			if !reasoningFields[field] {
				trimmed[field] = value
			}
		}
		if len(trimmed) < len(input) {
			plain, _ = json.Marshal(trimmed)
		}
	}
	var key []byte
	if len(row.KeyCiphertext) > 0 {
		key, err = s.cipher.Open(row.KeyCiphertext, row.KeyNonce)
		if err != nil {
			http.Error(w, "provider credential unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	target, err := url.Parse(c.BaseURL)
	if err != nil {
		http.Error(w, "provider endpoint unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	var transport http.RoundTripper = s.transport
	if plain != nil {
		transport = retryWithout{base: s.transport, plain: plain}
	}
	proxy := &httputil.ReverseProxy{
		Transport:     transport,
		FlushInterval: -1,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL = &url.URL{Scheme: target.Scheme, Host: target.Host,
				Path: strings.TrimRight(target.Path, "/") + suffix, RawQuery: r.URL.RawQuery}
			p.Out.Host = target.Host
			// An allowlist prevents cookies, client auth, forwarding headers and
			// proxy capabilities from reaching the upstream.
			p.Out.Header = http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}}
			if messages {
				p.Out.Header.Set("Anthropic-Version", "2023-06-01")
				if beta := p.In.Header.Get("Anthropic-Beta"); len(beta) <= 1024 && beta != "" {
					p.Out.Header.Set("Anthropic-Beta", beta)
				}
				if len(key) > 0 && c.Protocol == Anthropic {
					p.Out.Header.Set("X-Api-Key", string(key))
				} else if len(key) > 0 {
					// OpenRouter takes its usual bearer key on Messages too.
					p.Out.Header.Set("Authorization", "Bearer "+string(key))
				}
			} else if len(key) > 0 {
				p.Out.Header.Set("Authorization", "Bearer "+string(key))
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			contentType := resp.Header.Get("Content-Type")
			resp.Header = http.Header{"Content-Type": {contentType}}
			if resp.StatusCode >= 300 {
				// Never follow redirects or expose upstream error bodies/headers:
				// gateways sometimes echo their authorization/configuration.
				resp.Body.Close()
				message := `{"error":{"type":"provider_error","message":"Provider rejected the request. Check the connection URL, API key, model and quota in Settings."}}`
				if resp.StatusCode >= 500 {
					message = `{"error":{"type":"provider_error","message":"Provider is unavailable. Try again later."}}`
				}
				resp.StatusCode = http.StatusBadRequest // fail fast in CLI retry loops
				resp.Body = io.NopCloser(strings.NewReader(message))
				resp.ContentLength = int64(len(message))
				resp.Header.Set("Content-Type", "application/json")
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "cannot reach provider endpoint", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

// reasoningFields are the per-family switches that ask a model to reason.
var reasoningFields = map[string]bool{"reasoning_effort": true, "reasoning": true, "thinking": true,
	"chat_template_kwargs": true, "enable_thinking": true}

// retryWithout resends a request that the provider rejected (400) without its
// reasoning switches, once.
type retryWithout struct {
	base  http.RoundTripper
	plain []byte
}

func (t retryWithout) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(r)
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		return resp, err
	}
	resp.Body.Close()
	again := r.Clone(r.Context())
	again.Body = io.NopCloser(bytes.NewReader(t.plain))
	again.ContentLength = int64(len(t.plain))
	return t.base.RoundTrip(again)
}
