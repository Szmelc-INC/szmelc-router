# Changelog

All notable changes to szmelc-router (formerly freellm-router). Format
loosely follows Keep a Changelog.

## [Unreleased]

### Added
- The `ollama` provider takes its turn on the local GPU: before a request to an
  Ollama on this host it takes a lease on the model, shared with Agentic
  (`agentic gpu-gate`) and WrAPI, and keeps it for 30 s after the answer. When
  another model holds the GPU for longer than half of the provider's timeout,
  the chain goes on to the next entry, without a cooldown. See
  [one GPU, one model](docs/control-and-observability.md#one-gpu-one-model).
- Arch and Nix packages install a menu launcher (`szmelc-szmelc-router.desktop`,
  category X-Szmelc) and icons (SVG, PNG 32-256). The Arch package now conflicts
  with `szmelc-code`, which ships the same files.
- `accounts`: account provisioning for free-tier keys. A services list
  (`defaults/accounts.yaml`: sign-up/key pages, free tier, key format, phone,
  captcha, payment, mode), the agent prompt (`defaults/account-provisioning.md`),
  `accounts run [--dry-run]` (skips services with a key, a payment need or a
  local key; one agent per missing service), `accounts store NAME
  --from-clipboard` (format check, `secrets.set`, value never printed) and one
  batch queue for captchas/SMS/2FA (`accounts queue`). Identity stays in local
  config ($SZMELC_ACCOUNTS_EMAIL or ~/.config/szmelc/accounts.yaml).
- Refusals go to the local model: a non-streamed answer that reads as a
  refusal is asked once more of `control.refusal_local` (default
  `ollama/srchmnmichael/Qwen3.8-Uncensored:q4_K_M`, `ctl refusal-local`),
  while the GPU quiet gate (`$XDG_RUNTIME_DIR/gpu-gate.json`) is open and
  the provider is not disabled; `X-Freellm-Fallback-Reason: declined` marks it.

### Fixed
- `serve` ignored `server.host` and `FREELLM_HOST` and always bound all
  interfaces unless `--host` was given. Both now work; `--host` still wins.
- A `server:` block without `port` was dropped as a whole, so a config with
  only `auth: {mode: bearer, keys: [...]}` left the server open. Unset `host`,
  `port` and `auth.mode` now keep their defaults.
- `X-Freellm-Fallback: off` (and the `control` profile) no longer answers an
  unknown model with the first entry of the `auto` route: it returns 404
  `model_not_found` (Anthropic API: `not_found_error`) without an upstream call.
  With fallback on, unknown models still go to `auto`.
- `/v1/usage`: a provider whose last answer was HTTP 402 (no credits/plan) shows
  status `no credit` instead of `ok`.
- Forever mode fails fast on errors no wait can fix (400 unknown model such
  as Z.ai `1211`, 401/403/404, 429 no balance such as Z.ai `1113` or OpenAI
  `insufficient_quota`) and returns the upstream message instead of retrying
  until the client times out. Such a chain failure answers 402
  `billing_error` (no balance) or 400 `invalid_request_error` instead of a
  retryable 502/429. No-balance 429s now get the long cooldown.
- `main` builds again: the `/v1/messages` files imported the old module path.
- `GET /v1/health` crashed the server ("concurrent map writes"): the
  parallel provider probes wrote one map without a lock.

### Changed
- **The default bind address is now `127.0.0.1`** (was `0.0.0.0`, open to the
  LAN with auth off). For LAN use pass `--host 0.0.0.0` (or set `server.host`)
  and enable bearer auth; without auth `serve` logs a warning. The Docker image
  passes `--host 0.0.0.0` itself and works as before.
- `zai` and `glm` aliases try `zai/glm-4.7-flash` (free, answers at $0 balance;
  checked live 2026-12-27) before `zai/glm-5.3-flash` (paid, error 1113 at
  $0). The agentic catalog uses the free model too. `glm` still starts with
  `zai_global/glm-4.6`, a current but paid model.
  At busy hours the free model can answer 429 code 1305 (overloaded).
- Default port is now 8788 (was 8787, which is WrAPI's): `serve`, the CLI
  client and `env` no longer point at WrAPI when no port is configured.
- `SZMELC_ROUTER_URL` (base, `/v1` optional) is the router address for the
  CLI client, ahead of `FREELLM_URL`; `env` prints it, and
  `SZMELC_ROUTER_KEY` when a real key is set. One-endpoint contract for all
  Szmelc tools: docs/integrations.md.

### Fixed
- The server dropped provider `headers` and `proxy` while building its router
  (`NewFromConfig`): the `wrapi` loop guard header and per-provider proxies
  were never sent. Both are now kept.
- Loop guard travels: a provider with an `X-Szmelc-Hop` header sends the
  incoming hops plus its own (`wrapi,szmelc-router`), so WrAPI → router →
  WrAPI is refused by WrAPI; an upstream `508` gets no cooldown and the chain
  moves on.
- Non-stream body `freellm_via` names the provider that answered (same as
  `X-Freellm-Routed-Via`), not the requested entry, after a fallback.

### Added
- **Secret store** (`secrets:` config block): keys are read at startup from an
  external store (GNOME keyring via `secret-tool`, pass, …) instead of a
  plain-text file; only names the router uses, env wins, nothing on disk.
  New `szmelc-router keys` (names + status env/store/missing), `keys store`,
  `keys set NAME` (stdin/hidden prompt), `keys rm NAME`. Values never printed.
- **WrAPI provider** `wrapi` (kind scraper — prompts leave the machine —,
  `${WRAPI_URL:-http://127.0.0.1:8787}/v1`, in no default route): web AI chats
  as models `wrapi/auto`, `wrapi/pool`, `wrapi/<driver>`. See docs/integrations.md.
- **Loop guard** `X-Szmelc-Hop`: the router answers 508 to a request that
  already passed through a szmelc-router (middleware `hop`).
- Provider fields **`headers`** (extra request headers) and **`proxy`**
  (per-provider http/https/socks5 proxy, e.g. a SilkRouter relay).

### Fixed
- **Provider endpoints and retired model ids, checked live on 2026-11-13.**
  - Groq retired `llama-3.3-70b-versatile` and `llama-3.1-8b-instant` (404).
    Routes, the agentic catalog and examples now use `openai/gpt-oss-120b`
    and `openai/gpt-oss-20b`.
  - Cohere: `base_url` is now the OpenAI-compatible
    `api.cohere.ai/compatibility/v1` (the native `/v1` answered 405).
    Default model `command-a-03-2025`, added to `smart`.
  - Cloudflare Workers AI: `base_url` now includes the account,
    `…/accounts/${CLOUDFLARE_ACCOUNT_ID}/ai/v1` (it was a bare host, 404).
    New `cloudflare` alias, and `@cf/meta/llama-3.3-70b-instruct-fp8-fast`
    added to `fast`.
  - Z.ai: international endpoint `api.z.ai/api/paas/v4`, model
    `glm-5.3-flash`.
  - Chutes: `llm.chutes.ai/v1`, model `zai-org/GLM-5.3`.
  - Ollama Cloud: `ollama.com/v1`, new `ollama_cloud` alias.
  - Z.ai, Chutes and Ollama Cloud now reach the API but need a positive
    balance or plan; their notes say so.
  - Google: `key_env` now reads `GEMINI_API_KEY` before `GOOGLE_API_KEY`
    (checked live 2026-12-26). `GOOGLE_API_KEY` is often a general Google
    Cloud key; Gemini answers it with HTTP 400 `API_KEY_INVALID`.
  - A key the upstream rejects no longer takes the provider down. On 401, or
    on a 400/403 whose body says the key is invalid (Gemini's
    `API_KEY_INVALID`), the same request is retried with the next key, and
    the rejected key is skipped for an hour. Before, Gemini's 400 put the
    whole `google/<model>` into a 1 h cooldown with no try of the other key.
    A rejected key is reported as HTTP 401 `API key rejected …`.
  - A user config generated by an older `config init` still carries the old
    providers and routes and overrides these fixes. Regenerate it or delete
    its `providers:`/`routes:` sections.

### Added
- **FreeLLMAPI live: mode `live`, routing by richness.** Put a FreeLLMAPI
  Premium key in `FREELLM_API_KEY` (`fla_…`). The router checks it
  (`GET api.freellmapi.co/v1/license/check`), pulls the signed live catalog
  (`/v1/latest`, Ed25519-verified against FreeLLMAPI's pinned key), adds up
  to 300 of its models to the task router, and makes `live` the default mode
  unless one is set. `live` is all in, ranked by size class, then context,
  then free daily quota. A sidecar key (`freellmapi-…`) is checked against
  `$FREELLMAPI_URL/v1/models` and adds `freellmapi/auto:smart` and
  `freellmapi/auto`. The verdict is cached (license 6 h, catalog 12 h, 7 days
  of grace during an outage). With no key there is no network call.
  New: `szmelc-router live [status|check|sync]`, `GET /v1/live`, model
  `live` (= `agent:live`), the `live:` config section, and the env vars
  `FREELLM_LIVE` and `FREELLM_LIVE_CACHE`. `chat` and `exec` default to
  `live` while it is the live default. Guide:
  [docs/freellmapi-live.md](docs/freellmapi-live.md).
- **MIT license, Arch `PKGBUILD` and Nix flake.**
  - `PKGBUILD` (`szmelc-router-git`) builds a PIE binary, runs `go test`, and
    installs the zsh/bash/fish completions, the license, the docs and the
    `freellm-router` symlink.
  - `flake.nix` provides `packages.default`, `apps.default` (`nix run`) and a
    `devShell`.

### Fixed
- **freellmapi sidecar provider**: the default URL is now
  `http://localhost:3001/v1`, FreeLLMAPI's real port, with the `/v1` that
  `openailike` needs. It sends its key (`key_env: FREELLMAPI_API_KEY|FREELLMAPI_KEY`).
  Before, it pointed at `:5174` without `/v1` and never sent a key.
- A FreeLLMAPI key in `FREELLM_API_KEY` is no longer used as the router's
  own bearer by `env` and the CLI client, so the license never lands in
  `OPENAI_API_KEY`.

### Changed
- **Repository renamed** from `Szmelc-INC/Procesor-Fiutta` to
  `Szmelc-INC/szmelc-router` (GitHub redirects the old URLs). The Go module
  path now matches it, so `go install
  github.com/Szmelc-INC/szmelc-router/cmd/szmelc-router@latest` works.
- **Renamed to szmelc-router.** The binary, `cmd/szmelc-router`, the Go
  module (`github.com/Szmelc-INC/szmelc-router`), Docker image and compose
  project, `owned_by`/`service` fields and the User-Agent now carry the new
  name. Per-user files move to `~/.config/szmelc/`, `$XDG_DATA_HOME/szmelc/`
  and the user cache dir's `szmelc/`; existing `freellm/` files are still
  read until a `szmelc/` one exists. `make install` and the Docker image keep
  a `freellm-router` symlink. `FREELLM_*` env vars, `X-Freellm-*` headers,
  `freellm_*` metrics and provider names are unchanged. Embedders must update
  their import path.

### Added
- **Event ledger.** One JSONL log of every request (failures included),
  every upstream attempt (status, latency, tokens, the provider's
  `x-ratelimit-*` snapshot, cooldown applied), every task decision,
  session and control change. It is written by the server (rotated) and by
  every CLI process. Old usage journals still read. Config: `ledger:`
  (`file`, `content: off|preview|full`, rotation, `disabled`). **Note:**
  the default `content: preview` stores the first 200 characters of each
  prompt and answer on disk, which the old journal never did. Set
  `ledger.content: off` to keep them out.
- **Usage & limits**: `freellm-router usage` (`limits`, `quota`;
  `--models --all --watch --json`) and `GET /v1/usage`. Shows rolling
  1m/1h/24h/today windows per provider and model, measured against limits
  you declare (`limits:` per provider, never guessed), plus the provider's
  own last quota snapshot, live cooldowns and a status for each provider.
- **History**: `freellm-router history` (`log`). Filters: `--since/--until`,
  `--kind`, `--session`, `--provider`, `--errors`, `--grep`, `-n`. Also
  `--follow`, `history sessions`, `history show <id>`, and
  `history export --format jsonl|json|csv`. Over HTTP: `GET /v1/history`
  (`?follow=1` streams Server-Sent Events) and `GET /v1/sessions`.
- **Control plane** (`control:` config, `freellm-router ctl`,
  `GET/PUT/PATCH /v1/control`, `DELETE /v1/cooldowns`):
  - **∞ auto** profile: fallback, then wait out cooldowns and retry until
    answered, bounded by request cancellation and `max_wait_s`. It escalates
    once to `auto` and enforces budgets.
  - **⛭ control** profile: no fallback, no silent retries, budgets enforced.
  - Other controls: pause/resume, disable providers, allow-list, max
    attempts, escalation route.
  - **Pre-call hooks** can veto or rewrite a call. They fail closed: a hook
    that cannot run vetoes the call. **Post-call hooks** run for auditing.
    Hooks come from the config file only; the API refuses to set them.
  - Without auth, the mutating endpoints and the history/sessions
    endpoints only answer loopback clients.
  - Per-request overrides: `X-Freellm-Profile`, `-Fallback`, `-Forever`,
    `-Max-Attempts`, `-Tags`.
- **Integrations**:
  - `exec` (`ask`, `run`): a one-shot call for scripts. It reads context
    from stdin and `--file`, takes `--profile`, `--forever` and
    `--deadline`, prints `--json`, and has stable exit codes (0 ok, 1 error,
    2 all failed, 3 vetoed). `--no-stdin` / `FREELLM_NO_STDIN=1` for
    harnesses that keep stdin open.
  - `env`: prints `OPENAI_BASE_URL` and the related variables for sh, fish,
    powershell, dotenv or json.
  - `wrap -- <cmd>`: runs any harness as one tracked session. It uses the
    running server or starts a private one, and passes through the exit
    code.
  - **Sessions** can be set with the base URL `/s/<id>/v1`,
    `X-Freellm-Session`, `metadata.session`, `--session` or
    `$FREELLM_SESSION`.
- **Interactive TUI** (`freellm-router tui`, aliases `ui`, `top`), built on
  bubbletea. Tabs: dashboard (sparkline, top providers, failures), usage,
  history (search/filter/follow/detail), sessions, streaming chat, and a
  control panel that can save its settings to the config. It works live
  against a server or locally from the ledger.
- `GET /v1/ping`. Response headers `X-Freellm-Request-Id` and
  `X-Freellm-Session`. Global `-m` shorthand for `--model` and `--url` flag.
- `pkg/router`: `SetControl`, `SetLimiter`, `SetOnAttempt`, `SetOnTask`,
  `WithOverride`, `Resolve`, `Cooldowns`, `ClearCooldowns`, `Unavailable`,
  `KeyCount`. `internal/core`: per-attempt observer, `StreamOut.Meta`
  (status and rate-limit headers), per-call options (gate, maximum entries
  and attempts), typed `ChainError`.

### Fixed
- The server wrote two usage records per successful chat and none for
  failed ones. It now writes exactly one record per request, errors
  included.
- `serve` wrote no usage journal unless `server.usage_file` was set, while
  `stats` read the default path. Both now use the same default ledger.
- `stats` panicked on a `via` without `/`, and on keyed records without
  token counts.
- The in-flight request counter was not atomic.
- **Task-router modes.** **[Rozkład Jazdy]** (`rozklad-jazdy`) is the new
  default everywhere. It goes all in: the strongest available model first,
  then the biggest context, with cost, speed and rule tier caps ignored, and
  every eligible model in the chain. **Jako Tako** (`jako-tako`) is the
  previous "just enough" behavior. You can switch with:
  - `agentic.mode` in the config, or `freellm-router mode <id>`, which writes
    only that key;
  - `FREELLM_TASK_MODE`;
  - `GET`/`PUT /v1/route/mode` on a running server;
  - per request: `agent:<mode>`, `X-Freellm-Task-Mode`, `metadata.task_mode`,
    or `chat` / `route --mode`.

  `/v1/models` lists `agent:<mode>` variants. Decisions and headers carry the
  mode.
- **Agentic task router** (`internal/agentic`, `defaults/agentic.yaml`):
  `model: "agent"` / `"task"` classifies the last user message (role +
  complexity 1-5, EN+PL cues), computes the "just enough" tier, and routes
  the cheapest sufficient model first → stronger (escalation) → weaker
  (best effort). Hard filters: tool calling, context size, local-only,
  availability (keys, daemon, *pulled* Ollama models, cooldown). Non-stream
  quality gate re-picks one tier up on empty/filtered answers. Overrides:
  `agent:code:4`, `X-Freellm-Task`, `metadata.task`. Every pick carries a
  reason and every candidate's "why it lost".
- `GET /v1/route` (catalog + availability), `POST /v1/route` (decision
  preview, no upstream call), `X-Freellm-Task*` response headers, task
  aliases in `/v1/models`.
- CLI `route` (preview, `--all`, `--catalog`, `--role/--complexity/--tools/--local`);
  `chat --via` also prints the task reason.
- `pkg/router`: `IsTaskAlias`, `PlanTask`, `TaskSpec`, `TaskAvailability`,
  `TaskAliases`, `RouteOpts.Task`, `Sinks.Task`, `Config.Agentic`.
- `agentic:` config section, validated by `config validate`.
- `internal/server` tests (httptest).

### Fixed
- Gemini: `gemini-2.5-pro` now returns 404 for new users, and Pro's free-tier
  quota is 0. The `smart` route and the catalog moved to the `-latest`
  aliases (`gemini-flash-latest`, `gemini-flash-lite-latest`). The task
  router's `gemini-pro` entry (`gemini-pro-latest`) is off by default, and
  `gemini-flash-latest` is the tier-4 entry.
- `chat --no-stream --via` printed an empty route (a shadowed variable).
  `chat --via` with `agent` now reports the actual decision, and the
  fallback that served it, instead of re-planning after the fact.
- Non-streaming `/v1/chat/completions` wrote SSE chunks (and a
  `text/event-stream` content type) before the JSON body, so non-stream
  OpenAI clients got an unparseable response. Text and tool deltas are now
  only buffered when `stream` is false.
- `cmd/freellm-router/main.go` was never committed: the bare
  `freellm-router` pattern in `.gitignore` matched the directory, so
  `make build`, CI and the Docker image could not build. Pattern anchored.
- Every chat request fetched `/models` from **every** provider (43
  sequential HTTP calls) to build a map the default policy never reads.
  It is now only built for policies that implement `KnownModelsPolicy`.
- `go.mod`: cobra marked as a direct dependency.
- Plugin tests ran a committed Linux `bin/go-example` binary (`exec format
  error` on macOS CI); they now build the plugin for the host platform.
- CORS: `X-Freellm-Task` allowed as a request header; routing headers
  exposed to browser clients.

## [v1.0.0-rc1] — 2026-11-02

### Added
- **Step 1** — Go rewrite: module + layout, 3-layer config loader
  (embedded defaults → file → env/.env, `${VAR:-default}` expansion),
  full domain model (provider, catalog, requests, errors, cooldown,
  keys), 43 known sources + 35 route aliases moved out of the python
  file into data (`defaults/*.yaml`).
- **Step 2** — OpenAI-compatible provider (SSE, tools pass-through,
  multiple auth styles) + fallback router (chain resolution, cooldown
  short/long, key rotation, retry budget, "via" label) and the public
  `pkg/router` API.
- **Step 3** — Cobra CLI: `chat`, `models`, `probe`, `providers
  list|add|remove|test`, `notes`, `config path|show|validate|init`,
  global `--config/--provider/--model/--timeout/--json`.
- **Step 4** — OpenAI-compatible HTTP server: `/v1/chat/completions`
  (streaming + sync, exact OpenAI shapes), `/v1/models`, `/v1/health`,
  `/v1/notes`, `/v1/metrics`; middleware chain (logging, CORS, bearer
  auth, per-key rate limit, usage journal, panic recover); TLS,
  graceful shutdown, `--once` mode.
- **Step 5** — Native adapters for Ollama and g4f-class sidecars; the
  **external plugin protocol** (stdio JSON-RPC 2.0) with crash →
  cooldown + restart; `pkg/pluginhost` for Go plugins; reference Go
  and Python plugins.
- **Step 6** — Catalog: merged sources (live provider `/models`,
  embedded free-tier notes, remote feeds — freellmapi,
  awesome-llm-apis, free-ai-models), on-disk cache with TTL
  (the `discover`/`doctor` CLIs planned for this step landed as the
  catalog package + `models`/`notes` consumption; dedicated commands
  deferred).
- **Step 7** — Usage JSONL journal with rotation + `stats` CLI;
  config-driven jittered backoff per status class; constant-time
  bearer compare; per-provider in-flight cap; shared HTTP transport
  pool; secret redaction in logs/journal; SSRF guard for loopback
  sidecars (`allow_insecure_upstream: true`); fuzzable SSE parser;
  200-stream concurrency soak against fakes.
- **Step 8** (this release):
  - static cross-compiled binaries (linux/darwin × amd64/arm64,
    windows/amd64) via `make release` + SHA256SUMS;
  - `docker/` — distroless image, standard compose stack (router +
    g4f + ollama), and a **zero-key** compose (g4f sidecar +
    python-example plugin + router);
  - `pkg/router` promoted to a **stable public API** with godoc +
    `example/embed.go` (< 30 lines);
  - docs: `docs/integrations.md` (OpenAI py/JS, curl, Claude Code,
    Open WebUI, LibreChat, LiteLLM, MCP, Go embed),
    `docs/config-reference.md` (generated from schema),
    `docs/plugin-protocol.md`, `docs/adding-a-source.md`;
  - `freellm_router.py` and `MODELS.md` deprecated (kept in-repo with
    banners); fresh README;
  - GitHub Actions CI (Linux + macOS, python-plugin step).

### Fixed
- Journal rotation could lose a line that didn't fit the fresh file
  (append-after-rotate now guarantees one-line space).
- `config init` now works with a not-yet-existing `$FREELLM_CONFIG`
  and honors that variable (previously always wrote the XDG path).
- Default sidecar entries (llmcycle, freellmapi) opt in to the
  loopback SSRF guard; test fixtures that target loopback fakes do
  the same.

[unreleased]: #
[v1.0.0-rc1]: #v100-rc1
