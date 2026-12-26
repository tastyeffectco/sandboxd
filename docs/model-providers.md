# Local and remote models with OpenCode, Pi, Codex and Claude Code

Choose the coding agent independently of the model server. **OpenCode** and
**Pi** can both use operator-configured **OpenAI-compatible Chat Completions**
or **Anthropic-compatible Messages** APIs. This includes local model servers
and gateways such as LiteLLM. No provider-specific SDK or AWS credentials are
required in sandboxd core.

The base image installs OpenCode **1.19.5** and Pi **1.4.0**
(`@earendil-works/pi-coding-agent`). Rebuild/upgrade the base image and recreate
existing sandboxes to install these versions; saving a connection itself needs
no restart.

## Console setup

The quickest way is **Settings → AI → Add an AI**: OpenRouter (one-click
sign-in in the desktop app), CometAPI (paste a key; it is checked with CometAPI
before saving, and the connection starts on its `auto` model), a ChatGPT
subscription through Codex, or **Something else**, which opens the full form
below. **New chats use** on the same page sets the AI every new chat starts with
(`agents.default_ai` in `/v1/settings`).

For any other server:

1. Open **Settings → Model connections → Add connection** (under Advanced).
2. Enter a name, API format, API base URL, and optional API key.
3. Add the server's exact model IDs or gateway aliases. Slashes and colons are
   preserved. The first model is the connection's default.
4. Set each model's context window and maximum output under **Token limits**.
   Defaults are 32,768 context tokens and 4,096 output tokens; adjust them to
   match your server.
5. Save, then choose a model and click **Test model**. This explicitly sends a
   small inference request; remote provider charges can apply.
6. In any chat, click the **AI** button above the message box. Pick the
   **Coding tool** at the top (**OpenCode**, **Claude Code**, **Codex**, or
   **Pi** once connected), then a model from the list under it: the tool's own
   account models first, then every connection model that tool can run. Send a
   prompt as usual.

## Pick the coding tool, then the model

The tool is the program doing the work in your project; the model is the AI
it asks. They are chosen separately, and the tool always stays its official
CLI:

| Coding tool | Its own account | Connections it can use |
| --- | --- | --- |
| OpenCode | Free built-in models, or an OpenCode account | All of them |
| Claude Code | Claude Pro/Max sign-in: Sonnet, Fable, Opus, Haiku (each is that family's newest model, e.g. Fable 5.2); a Claude API key: every model the key can use | Anthropic-compatible ones (Anthropic, DeepSeek, Kimi, GLM, MiniMax, LiteLLM…) and OpenRouter |
| Codex | ChatGPT subscription or OpenAI key: every model the account offers to the installed Codex CLI | OpenAI-compatible ones that serve the Responses API (OpenRouter, OpenAI, LiteLLM…) |
| Pi | A Pi login | All of them |

The account lists come from the provider, not from a list inside sandboxd.
ChatGPT only shows the models the asking Codex version supports, so sandboxd
asks as the Codex CLI the image installs (`agentauth.CodexCLIVersion`; a test
keeps it equal to `image/Dockerfile`). Updating Codex in the image brings the
new models. Claude sign-in has no account to ask, so sandboxd offers Claude
Code's family names, which the CLI resolves to the newest model of each.

So someone who builds with Claude Code can switch it to DeepSeek V4 on
OpenRouter, or to Opus, from the same menu, and Claude Code keeps doing the
work.

Pi requires a connection. OpenCode also retains its existing built-in
provider/free-tier flow when **Built-in provider** is selected.

## Codex on a model connection

**Codex** can also use an **OpenAI-compatible** connection (OpenRouter, OpenAI,
or any gateway that serves OpenAI's **Responses API** at `<base URL>/responses`).
Codex speaks only that API, so it is not offered Anthropic-format connections,
and a gateway that only serves Chat Completions answers its requests with an
error. In a chat's **AI** button, pick **Codex** as the coding tool, then the
connection's model (in an app's chat or on Home).

runtimed starts `codex exec` with a `sandboxd` model provider pointing at the
connection proxy (`wire_api="responses"`), and gives Codex only the task's
short-lived capability token. The proxy accepts `POST …/v1/responses` with the
fields Codex sends (`model input instructions stream tools tool_choice
parallel_tool_calls reasoning store include prompt_cache_key text
max_output_tokens temperature top_p`), drops `client_metadata`, checks the model,
and adds the real key. As with the other agents, the key never enters a
workspace.

Verified with the real Codex 0.180.0 CLI, runtimed's adapter and the real proxy
against a local Responses fixture, including a sandboxd tool call
(`SANDBOXD_TEST_REAL_AGENTS=1 go test ./cmd/runtimed -run TestRealCodexConnection`).
Not yet checked against OpenRouter's live Responses API.

## Claude Code on a model connection

**Claude Code** can use any connection that serves Anthropic's **Messages
API**: an **Anthropic-compatible** connection (Anthropic, DeepSeek, Moonshot
Kimi, Z.ai GLM, MiniMax, a LiteLLM gateway…) or an **OpenRouter** connection,
since OpenRouter serves Messages next to Chat Completions at the same address.
Other OpenAI-compatible servers (Ollama, LM Studio, vLLM…) only speak OpenAI's
API, so Claude Code is not offered them; use OpenCode for those.

runtimed starts the official `claude` CLI with `ANTHROPIC_BASE_URL` pointing
at the connection proxy and the task's short-lived capability token as its API
key. Every model role (main, Opus/Sonnet/Haiku aliases, the small background
model, subagents) is set to the connection's model, because the proxy accepts
only that one. `CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS=1` keeps the request to
fields other Messages servers accept, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`
stops telemetry and update checks from going around the proxy, and
`CLAUDE_CODE_MAX_OUTPUT_TOKENS` follows the model's output limit. The proxy
accepts `POST …/v1/messages` (and `?beta=true`) with `model messages system
max_tokens stream tools tool_choice temperature top_p thinking top_k
stop_sequences output_config`, drops `metadata` (Claude Code puts a device and
session id there), checks the model and adds the real key: `x-api-key` for
Anthropic-format connections, the usual bearer key for OpenRouter. The project's
Claude sign-in is not used for these tasks, and the key never enters a
workspace.

Verified with the real Claude Code 2.1.357 CLI, runtimed's adapter and the real
proxy against a local Messages fixture, including a file write through Claude
Code's own tools (`SANDBOXD_TEST_REAL_AGENTS=1 go test ./cmd/runtimed -run
TestRealClaudeConnection`, as a non-root user: Claude Code refuses to skip
permissions as root).

## Endpoint examples

These are examples of addresses reachable **from the control-plane container**,
not from your browser or the sandbox:

| Server | API format | Example base URL |
| --- | --- | --- |
| Ollama on the same Docker network | OpenAI-compatible | `http://ollama:11434/v1` |
| LM Studio on a reachable host | OpenAI-compatible | `http://192.168.1.10:1234/v1` |
| vLLM / llama.cpp on the same network | OpenAI-compatible | `http://model-server:8000/v1` |
| LiteLLM gateway | Either supported format | `http://litellm:4000/v1` |
| Anthropic API | Anthropic-compatible | `https://api.anthropic.com/v1` |
| Hosted compatible gateway | Its supported format | `https://models.example.com/api/v1` |

Include the API prefix in the base URL. sandboxd appends `/chat/completions`
or `/messages`. It preserves an existing path prefix. Use a model with
streaming and tool/function calling support for coding tasks.

`localhost` inside the control-plane container means that container. For a
model running on your machine, use a reachable host address, a shared Docker
network name, or a host-gateway mapping appropriate to your Docker setup.
HTTP is supported for trusted local networks; use HTTPS for remote endpoints.
The API key can be omitted for a server that does not require authentication.

### LiteLLM and AWS Bedrock

Configure the Bedrock model and its AWS authentication **in LiteLLM** following
[LiteLLM's Bedrock guide](https://docs.litellm.ai/docs/providers/bedrock).
In sandboxd, enter the LiteLLM URL, its gateway API key, and the gateway's
`model_name` alias. Choose OpenAI-compatible Chat Completions or LiteLLM's
[Anthropic-compatible Messages endpoint](https://docs.litellm.ai/docs/anthropic_unified).

sandboxd talks to the gateway; LiteLLM handles AWS authentication and model
routing. This is gateway support for [#119](https://github.com/tastyeffectco/sandboxd/issues/119),
not native AWS SigV4 support. AWS account access, region permissions, and
individual Bedrock models must be verified in your own gateway.

## API

Use your normal sandboxd API authentication. See [OpenAPI](openapi.yaml) for
the full schema.

```sh
# Local keyless connection. Set API and SANDBOXD_API_KEY for your instance.
curl "$API/v1/model-providers" \
  -H "Authorization: Bearer $SANDBOXD_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "Local coder",
    "protocol": "openai-completions",
    "base_url": "http://ollama:11434/v1",
    "models": [
      {"id": "qwen2.5-coder:7b", "context_window": 32768, "max_tokens": 4096}
    ]
  }'

# Use the returned connection id. The same connection works with "opencode".
curl "$API/v1/sandboxes/$SANDBOX_ID/tasks" \
  -H "Authorization: Bearer $SANDBOXD_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "agent": "pi",
    "provider": "CONNECTION_ID",
    "model": "qwen2.5-coder:7b",
    "prompt": "Build a small todo app",
    "continue": true
  }'
```

For an authenticated gateway, supply `api_key` on creation. It is write-only:
list/create/update responses return `has_api_key`, never the key.
`PUT /v1/model-providers/{id}` replaces the public configuration. Omit
`api_key` to keep the saved key, or send `""` to remove it.
`DELETE /v1/model-providers/{id}` removes the connection.
`POST /v1/model-providers/{id}/test` with `{"model":"exact-model-id"}` performs
one small inference request. An empty object tests the first model.

An omitted task model selects the connection's first model. Explicit models
must exist in that connection. There is no silent fallback to a hosted provider
if a custom connection fails. Connections serve OpenCode and Pi (both
protocols), Codex (OpenAI-compatible with the Responses API) and Claude Code
(Anthropic-compatible, or OpenRouter); a task that pairs a tool with a
connection it can't speak to is refused with a 400 that says which to use.

## Credential and network boundary

Connections are instance-wide operator settings, protected by the regular
control-plane API authentication. Treat unrestricted API keys as administrative
access. The `upgrade` scope does not grant access to connection management.

- API keys are encrypted in SQLite with the instance's AES-GCM secrets key.
  Back up the database and `secrets.key` together.
- The upstream URL and key stay on the control plane. Runtimed receives the
  proxy URL, selected model, and a signed capability that expires after the task
  timeout plus one minute.
- Capabilities permit inference only for that connection and exact model.
  Updating/deleting a connection or restarting the control plane invalidates
  existing capabilities. Requests already in flight may finish.
- The proxy permits local/private addresses, blocks link-local/metadata,
  multicast and unspecified addresses, validates DNS results when dialing, and
  never follows upstream redirects.
- Client cookies/auth headers and gateway-routing overrides are not forwarded.
  Upstream error bodies and response cookies are removed to avoid accidental
  disclosure. Use the gateway's own logs to diagnose detailed upstream errors.
- Agent configuration files containing temporary capabilities are removed
  after each task. Conversation state is separate for each agent, connection,
  and model under runtimed's state directory, outside the app workspace.

The configured gateway is a trusted operator dependency: it receives prompts,
tool results, and its own API credential. A temporary capability is usable by
the sandbox for the selected model until it expires; it is not a spend budget.
This feature does not change the existing built-in credential proxy's access
model.

## Verification

Regular Go tests cover persistence, API dispatch, protocol routing, credential
redaction, model restrictions and connection revocation. Console tests cover
creation, editing, testing and choosing a connection.

The opt-in real-agent suite runs the pinned CLIs against deterministic local
protocol servers **through the actual credential proxy**. It checks real file
tool execution, model aliases, usage, continuation, provider errors and
cancellation. CI runs it on Linux amd64 and arm64:

```sh
# Install the versions pinned in image/Dockerfile, then:
cd control-plane
SANDBOXD_TEST_REAL_AGENTS=1 go test ./cmd/runtimed -run TestRealProviderAgents -v
```

For a live model behind a gateway supporting both formats:

```sh
cd control-plane
SANDBOXD_TEST_LIVE_PROVIDER_URL=http://127.0.0.1:4000/v1 \
SANDBOXD_TEST_LIVE_MODEL=your-gateway-alias \
SANDBOXD_TEST_LIVE_API_KEY=your-test-gateway-key \
go test ./cmd/runtimed -run TestLiveCompatibleProviders -v -timeout=50m
```

This executes two turns for each of four agent/protocol combinations and can
incur provider charges. It is never enabled automatically. Each conversation
must create and then update the requested file using the real model and agent
tools.

Browser workflow checks run with
`cd console && pnpm exec playwright test --config playwright.providers.config.ts`.
They use API fixtures; API and real-agent integration are tested separately.

### LiteLLM with a Codex subscription

LiteLLM 1.106.0's `chatgpt` backend accepts the OpenAI-compatible path, but its
Anthropic bridge leaves array-shaped system prompts as Responses `system`
messages. The Codex subscription backend rejects those with
`System messages are not allowed`. The chat-completions routing setting alone
does not fix this case.

The optional [gateway example](../examples/litellm-codex/config.yaml) uses
LiteLLM's supported [request callback](https://docs.litellm.ai/docs/proxy/call_hooks)
to convert text-only system blocks to a system string, which LiteLLM moves into
Codex's `instructions` field. Every text block is kept in order; messages, tools,
model IDs and other options are unchanged. Unknown block types or fields fail
explicitly instead of losing instructions. Anthropic per-block `cache_control`
is omitted for this Codex route, which does not implement that caching format.

The callback is **opt-in on the LiteLLM gateway**; sandboxd does not rewrite
system prompts or install it automatically. It only applies to the exact gateway
aliases listed in `SANDBOXD_CODEX_LITELLM_MODELS`. Other models retain their
original requests. The example requires LiteLLM 1.106.0 and an existing valid
LiteLLM ChatGPT login in `CHATGPT_TOKEN_DIR`.

```sh
# From the repository root, in an environment with LiteLLM 1.106.0 installed:
export SANDBOXD_CODEX_LITELLM_MODELS=subscription-coder
# Use an exact ID returned by your connected account's catalog, not an alias guess.
export SANDBOXD_CODEX_LITELLM_MODEL='chatgpt/<exact-account-model-id>'
export CHATGPT_TOKEN_DIR='/path/to/your/existing/litellm/chatgpt-login'
# Supply LITELLM_MASTER_KEY through your gateway's secret configuration.
export PYTHONPATH="$PWD/examples/litellm-codex${PYTHONPATH:+:$PYTHONPATH}"
litellm --config examples/litellm-codex/config.yaml --host 127.0.0.1 --port 4000
```

In sandboxd, configure the gateway's reachable `/v1` URL, its master key, and the
exact configured alias `subscription-coder`. Either supported protocol can be
selected. For a gateway on another host/container, configure the listener and
network access appropriately; loopback above is suitable for a local test.

Live verification with this callback completed file creation and continuation
for OpenCode and Pi over both protocols. A separate real-model check verified that instructions
from multiple system blocks still controlled the answer. The Python regression
suite checks text/order preservation, untouched unrelated model requests, and
rejection of unsupported content without requiring LiteLLM or credentials:

```sh
python3 -m unittest discover -s examples/litellm-codex -p 'test_*.py'
```
