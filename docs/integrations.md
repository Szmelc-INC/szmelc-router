# Integrations — copy-paste blocks

Point any OpenAI-compatible client at szmelc-router. The router listens on
`http://<host>:8788/v1`, speaks exact OpenAI shapes (streaming `SSE` +
non-streaming), and the `model` field accepts a route alias (`auto`, `free`,
…), an exact `provider/model`, or a bare model id.

Base URL used below: `http://localhost:8788/v1`.

## One endpoint for every Szmelc tool (MEGAZORD contract)

Every Szmelc tool that calls a model (agentic, szmelc-core, szmelc-code,
Interlace, Kombinat modules) talks to this router and nothing else; WrAPI's
web chats sit inside it as the `wrapi` provider.

| | value |
|---|---|
| base | `$SZMELC_ROUTER_URL` (no `/v1`), default `http://127.0.0.1:8788` |
| OpenAI base URL | `$SZMELC_ROUTER_URL/v1` |
| key | `$SZMELC_ROUTER_KEY` when the server has `auth.mode: bearer`; otherwise any non-empty string |
| model | `$SZMELC_ROUTER_MODEL`, default `auto`; `wrapi/auto` (or `wrapi/<driver>`) = the web chats |

```bash
eval "$(szmelc-router env)"    # SZMELC_ROUTER_URL + OPENAI_BASE_URL/API_BASE/API_KEY (+ SZMELC_ROUTER_KEY)
```

Port 8788 is the router, 8787 is WrAPI: a tool that wants the router never
defaults to 8787.

## FreeLLMAPI (live catalog and sidecar)

```bash
export FREELLM_API_KEY=fla_…                 # Premium "live" license: the router checks it and defaults to mode live
szmelc-router live                           # what was found, license, catalog version, mode
# optional sidecar (your own FreeLLMAPI server)
export FREELLMAPI_URL=http://localhost:3001  # without /v1
export FREELLMAPI_API_KEY=freellmapi-…       # unified key from its dashboard
```

Ask for it from any client with `"model": "live"`. Details:
[freellmapi-live.md](freellmapi-live.md).

## WrAPI (web AI chats, both directions)

[WrAPI](https://github.com/Szmelc-INC/WrAPI) drives Google AI Mode, ChatGPT
and other web chats through a real browser and speaks the OpenAI format. The
two are one routing layer:

```bash
# router → WrAPI: the built-in `wrapi` provider (kind scraper, keyless)
export WRAPI_URL=http://127.0.0.1:8787        # default; WrAPI's own port
szmelc-router chat --model wrapi/auto "hi"    # or wrapi/google-ai, wrapi/pool

# WrAPI → router: models `router/<route or provider/model>` in WrAPI
wrapi ask -d router/fast "hi"                 # WrAPI forwards to this router (default :8788)
```

`wrapi` is in no default route: web answers take 10–90 s, so ask for it by
name or put it at the end of your own route. Its kind is `scraper`, not
`local`: prompts go to Google, ChatGPT and the other sites, so `--local` and
"keep it on this machine" never pick it. The router's client timeout (120 s)
and cooldowns apply, so WrAPI's multi-step `chain/…` models mostly do not fit
through it. A WrAPI with a `token` needs your own `wrapi` entry with
`kind: keyed` and `key_env: WRAPI_TOKEN`; an entry of your own replaces the
built-in one whole, so keep its `headers: {X-Szmelc-Hop: szmelc-router}`
(the loop guard). The router defaults to port 8788 and WrAPI to 8787, so
both run side by side (8788 is also what WrAPI expects). A loop guard keeps the two from bouncing a request
forever: the `wrapi` provider sends `X-Szmelc-Hop: szmelc-router`, WrAPI
then neither lists nor serves its `router/…` models, and the router answers
`508 Loop Detected` to any request that already passed through it (a router
whose `wrapi` entry points at itself included).

### One pool: the contract between the two

| | szmelc-router | WrAPI |
|---|---|---|
| its models in the other | `router/<route>` or `router/<provider>/<model>` (stateless passthrough) | `wrapi/<driver>` (web chats, API drivers, `auto`, `pool`, `chain/…`) |
| default address | `http://127.0.0.1:8788/v1` | `http://127.0.0.1:8787/v1` |
| auth | none on loopback; a server key → WrAPI setting `router_token` or `$WRAPI_ROUTER_TOKEN` (and `key_env` in a copy of its `szmelc-router` driver) | none on loopback; a `token` → a `wrapi` entry with `kind: keyed`, `key_env: WRAPI_TOKEN` |
| loop guard | adds `szmelc-router` to `X-Szmelc-Hop`, 508 if already there | adds `wrapi`, 508 if already there |
| limits/failover | its own routes, cooldowns, keys | its own health, cooldowns, `auto`/`pool` |

The hop list travels: the `wrapi` entry (any provider with an
`X-Szmelc-Hop` header) sends the hops the incoming request already had plus
its own, so `client → WrAPI → router → WrAPI` reaches WrAPI as
`wrapi,szmelc-router` and is refused there. A `508` from an upstream says
nothing about its health: the router puts no cooldown on it and goes on to
the next entry of the chain. WrAPI's own API driver `szmelc-router`
(`wrapi/szmelc-router`, this router's `auto` route) is not listed to the
router and refuses requests that came through it.

WrAPI also has API drivers for the keyed providers (`wrapi/groq-api`,
`wrapi/openrouter-api`, `wrapi/gemini-api`, …): handy for WrAPI's chains
and pools, but from the router ask the provider itself (`groq/…`), not the
detour.

To put WrAPI's web chats at the end of a route, in your own config:

```yaml
routes:
  free+web: [groq/openai/gpt-oss-120b, google/gemini-2.5-flash, wrapi/auto]
```

## SilkRouter (proxies per provider)

[SilkRouter](https://github.com/Szmelc-INC/SilkRouter) (`px`) keeps scanned,
ranked proxies and runs a local relay (SOCKS5 + HTTP, upstream rotation).
Route the whole router through it, or only chosen providers:

```bash
px relay --daemon --best                      # 127.0.0.1:18080
eval "$(px relay env)"; szmelc-router serve   # everything (loopback sidecars stay direct)
```

```yaml
providers:
  - name: pollinations                        # per-IP limits: rotate the IP instead
    impl: openailike
    base_url: "https://text.pollinations.ai/openai"
    kind: keyless
    proxy: "socks5://127.0.0.1:18080"
```

Public proxies see your traffic: keep keyed providers off them.

## Any script, harness or agent (no code changes)

```bash
eval "$(szmelc-router env --session my-run)"        # OPENAI_BASE_URL/API_BASE/API_KEY → the router
szmelc-router wrap --profile auto -- python agent.py   # run it as one tracked session
answer=$(szmelc-router exec -q "…") || exit $?        # one-shot from shell (exit 0/1/2/3)
```

`--profile auto` is infinite and fully automatic. `--profile control` gives
you exact control, and pre-call hooks can veto calls. Every call shows up in
`szmelc-router history --session my-run` and in `szmelc-router tui`.
Details: [control-and-observability.md](control-and-observability.md).

## OpenAI — Python SDK

```python
from openai import OpenAI

client = OpenAI(base_url="http://localhost:8788/v1", api_key="x")  # any string if auth.mode=none

# Streaming
stream = client.chat.completions.create(
    model="auto",   # or "free", "groq/openai/gpt-oss-120b", …
    messages=[{"role": "user", "content": "hello"}],
    stream=True,
)
for chunk in stream:
    print(chunk.choices[0].delta.content or "", end="", flush=True)

# Non-streaming (usage is populated when upstream reports it; -1 otherwise)
resp = client.chat.completions.create(model="free", messages=[{"role": "user", "content": "hi"}])
print(resp.choices[0].message.content, resp.usage)
```

## OpenAI — JS / TS SDK

```ts
import OpenAI from "openai";

const client = new OpenAI({ baseURL: "http://localhost:8788/v1", apiKey: "x" });

// streaming
const s = await client.chat.completions.create({
  model: "auto",
  messages: [{ role: "user", content: "hello" }],
  stream: true,
});
for await (const chunk of s) process.stdout.write(chunk.choices[0]?.delta?.content ?? "");

// sync
const r = await client.chat.completions.create({
  model: "free",
  messages: [{ role: "user", content: "hi" }],
});
console.log(r.choices[0].message.content);
```

## Plain curl

```bash
# Sync
curl -s http://localhost:8788/v1/chat/completions \
  -H 'content-type: application/json' \
  -d '{"model":"free","messages":[{"role":"user","content":"hi"}]}'

# Streaming (SSE; watch chunked text_delta events + [DONE])
curl -sN http://localhost:8788/v1/chat/completions \
  -H 'content-type: application/json' \
  -d '{"model":"auto","stream":true,"messages":[{"role":"user","content":"hi"}]}'

# Other endpoints
curl -s http://localhost:8788/v1/models     # aliases + live per-provider catalog
curl -s http://localhost:8788/v1/health     # per-provider availability (latency, keys, cooldown)
curl -s http://localhost:8788/v1/notes      # free-tier cheat sheet, as JSON
curl -s http://localhost:8788/metrics       # Prometheus text format
```

> With `server.auth.mode: bearer`, add `-H "authorization: Bearer <key>"`.

## Claude Code

```bash
# via a small OpenAI-compat proxy (claude-code-proxy, LiteLLM, or LiteLLM
# pass-through — any of these work) pointing upstream at the router
export ANTHROPIC_BASE_URL=https://your-litellm-proxy/
export ANTHROPIC_API_KEY=<proxy-credential>

# then
claude --model free       # the provider-agnostic alias travels through
```

Simplest zero-proxy route: run LiteLLM ([below](#litellm)) in front of
`/v1` and have Claude Code talk to it.

## OpenCode / pi (OpenAI-compatible harnesses)

Any harness that can be pointed at a custom OpenAI base URL takes:

```jsonc
// e.g. .opencode/config.jsonc or the harness's provider config
{
  "provider": {
    "name": "freellm",
    "base_url": "http://localhost:8788/v1",
    "api_key": "x",
    "models": ["auto", "free", "code"]   // route aliases behave as model ids
  }
}
```

`pi`: `pi serve`/agent config → add a model provider with `base_url` =
`http://localhost:8788/v1`, `api_key: x`, and use `free`/`auto` as the model
id. (See your harness's provider docs — the router side needs nothing special.)

## Open WebUI

1. Admin panel → **Settings → Pipelines / Custom Models** (or
   **Connections → OpenAI API** in newer builds).
2. OpenAI API Base URL: `http://localhost:8788/v1` (use the router's
   host:port — Open WebUI is usually in a container, so use the docker
   network name).
3. API Key: `x` (or your bearer key).
4. Custom models: `auto`, `free`, `code`, … — Open WebUI will list them; set
   context length generously (upstream decides).

## LibreChat

`config.yaml` (LibreChat):

```yaml
endpoints:
  custom:
    - name: Free LLM Router
      baseUrl: http://localhost:8788/v1
      apiKey: x
      models:
        default: [auto, free, code]
        fetch: true      # pulls /v1/models
```

## LiteLLM front (for Anthropic-shaped clients, Bedrock, etc.)

`litellm_config.yaml`:

```yaml
model_list:
  - model_name: auto
    litellm_params: {model: openai/auto, api_base: http://localhost:8788/v1, api_key: x}
  - model_name: free
    litellm_params: {model: openai/free, api_base: http://localhost:8788/v1, api_key: x}
```

## MCP server

szmelc-router exposes an OpenAI endpoint, not MCP. Two clean ways to bridge
for MCP clients (Zed, Claude, VS Code MCP) — either one is ~10 lines:

**Option 1 (recommended): a tiny MCP shim** wrapping the router:

```python
# mcp-freellm.py — one tool: chat(model, messages) → text. stdio MCP server.
import json, sys, urllib.request

RO = "http://localhost:8788/v1/chat/completions"

def tool_chat(args):
    body = json.dumps({
        "model": args.get("model", "free"),
        "messages": args["messages"],
    }).encode()
    req = urllib.request.Request(RO, data=body,
                                 headers={"content-type": "application/json"})
    with urllib.request.urlopen(req) as r:
        return {"content": [{"type": "text",
                             "text": json.load(r)["choices"][0]["message"]["content"]}]}

# …(wrap in your MCP framework of choice; the HTTP call above is the whole
#  integration surface — sync, non-streaming works everywhere)
```

**Option 2:** run the router behind any generic "OpenAI-as-MCP" adapter
(`openai-mcp`, etc.) with `base_url=http://localhost:8788/v1` and expose model
ids `free`/`auto`.

## Go (embed the core, no server)

```go
import "github.com/Szmelc-INC/szmelc-router/pkg/router"

r, _ := router.New(router.Config{
    Providers: []router.ProviderConfig{
        {Name: "groq", BaseURL: "https://api.groq.com/openai/v1", KeyEnv: "GROQ_API_KEY", Kind: "keyed"},
        {Name: "poll", BaseURL: "https://text.pollinations.ai/openai", Kind: "keyless"},
    },
    Routes: map[string][]string{"auto": {"groq/openai/gpt-oss-120b", "poll/llama"}},
})

var out string
via, done, err := r.Route(ctx, "auto",
    []router.Message{{Role: "user", Content: "Say hi."}}, "",
    func(s string) { out += s })
// via  = "groq/openai/gpt-oss-120b" (the provider that served)
// done = finish info + token counts when the upstream reports them
// (full runnable version: example/embed.go)
```
