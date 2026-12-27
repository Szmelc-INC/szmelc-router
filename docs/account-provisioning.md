# Account provisioning — free-tier keys, one batch of human steps

`szmelc-router accounts` gets the router the free-tier API keys it is still
missing. A browser-driving agent signs up for each service under the
owner's own identity, creates a key and stores it in the router's secret
store. Whatever only a human can do (captcha, SMS, e-mail code, 2FA, a ToS
question) goes to **one batch queue**. The owner works through it in one
sitting at the end, then runs the runner again and it resumes.

## Rules the agent follows

- **One account per service**, with the owner's identity: their e-mail,
  "Sign in with Google" / "Sign in with GitHub" on their existing accounts.
  No aliases, `+tags`, throwaway addresses or second accounts for more
  quota (most free tiers forbid that, GitHub's ToS among them).
- **No payments.** Services whose free tier needs a balance, a card or a
  license are skipped by the plan. An unexpected payment wall stops the agent.
- **It never solves or waits for captchas, SMS, e-mail codes or 2FA.** It
  queues them, leaves the tab on that step and exits.
- **Keys are never shown.** The agent presses the page's Copy button and runs
  `accounts store NAME --from-clipboard`. The value goes from the clipboard
  straight to `secrets.set`, the clipboard is cleared, and only the name is
  printed. Keys are scoped to inference wherever the site allows it.

The prompt is [`defaults/account-provisioning.md`](../defaults/account-provisioning.md)
(embedded; `--prompt FILE` overrides it). `accounts prompt SERVICE` prints it
for one service.

## The services list

[`defaults/accounts.yaml`](../defaults/accounts.yaml) is data, like
`providers.yaml`: one entry per service with its sign-up and key pages, key
format (plus an optional `key_regex` that `accounts store` checks), the free
tier as `providers.yaml` notes it, `phone` / `captcha` (yes · no · unknown),
`payment` (none · balance · card · license · unknown), the router provider
and `key_env`, `extra_env` (e.g. `CLOUDFLARE_ACCOUNT_ID`) and a `mode`:

| mode | meaning |
|------|---------|
| `signup` | new account with the owner's e-mail |
| `existing-account` | the owner already has it (Google AI Studio, GitHub Models): only create a key |
| `local` | key comes from a local service (FreeLLMAPI sidecar dashboard) |
| `skip` | never automated (the paid FreeLLMAPI live license) |

A test keeps every `key_env` equal to the provider's in `providers.yaml`.
Free tiers change often: "unverified" marks the values the agent must
re-check on the page. `--services FILE` uses another list.

## Identity (local only)

The sign-up e-mail never goes into this repo. The runner reads
`$SZMELC_ACCOUNTS_EMAIL`, else `email:` in `~/.config/szmelc/accounts.yaml`:

```yaml
# ~/.config/szmelc/accounts.yaml
email: you@example.org
```

`accounts run` reports it only as `email set (source)` / `email unset`.

## Commands

```bash
szmelc-router accounts                       # plan: service, key name, status, phone/captcha/payment, action
szmelc-router accounts run --dry-run         # plan + store/identity state, creates the empty queue file
szmelc-router accounts run --only groq,cerebras
szmelc-router accounts queue                 # the batch for the owner
szmelc-router accounts queue done 3          # or: --service mistral
szmelc-router accounts store GROQ_API_KEY --from-clipboard   # or the value on stdin
```

The status is `env`, `store` or `missing`. Any alternate in `key_env`
(`GEMINI_API_KEY|GOOGLE_API_KEY`) counts. Services with a key, a payment
need, or `local`/`skip` mode are skipped. A service that has its key but
lacks an `extra_env` value stays to do.

`accounts run` without `--dry-run` needs the identity and a `secrets.set`
command (see the `secrets:` block in [config-reference.md](config-reference.md)).
It then starts the agent once per service, in order, with the rendered
prompt on stdin and `SZMELC_ACCOUNTS_SERVICE`, `SZMELC_ACCOUNTS_QUEUE` and
`SZMELC_ACCOUNTS_EMAIL` in its environment. At the end it prints the
pending queue.

### The agent and its browser

The agent command is `$SZMELC_ACCOUNTS_AGENT` or `--agent`, default
`claude -p`. It needs a browser tool that works in the owner's logged-in
browser, so "Sign in with Google" works and captchas show up in the owner's
own window. Two options: claude-in-chrome on the owner's Chrome, or
browser-use. Allow it that tool plus `szmelc-router accounts …`, for
example:

```bash
export SZMELC_ACCOUNTS_AGENT='claude -p --allowedTools "mcp__claude-in-chrome,Bash(szmelc-router accounts:*)"'
```

The command runs under `sh -c`. The prompt calls the binary as plain
`szmelc-router` when that is what `PATH` finds, else by its absolute path:
check `accounts prompt SERVICE` and make the allow rule match it.

`extra_env` names (`CLOUDFLARE_ACCOUNT_ID`) are not provider keys, so the
router loads them from the store only when they are listed in
`secrets.names`; `accounts store` says so when one is missing there.

WrAPI has persistent browser profiles (`wrapi profile new accounts`) and a
`login` helper for its own chat drivers. It has no generic open-page or
fill-form API, so it cannot drive sign-ups by itself yet. Once it gains
one, pointing `--agent` at it is enough.

## The batch queue

The queue is a JSONL file: `$SZMELC_ACCOUNTS_QUEUE`, default
`~/.local/state/szmelc/accounts-queue.jsonl` (mode 0600). One line per step:

```json
{"id":1,"service":"mistral","kind":"sms","url":"https://console.mistral.ai/…","note":"phone verification for the free plan","created":"…"}
```

`kind` is one of `captcha`, `email-verify`, `sms`, `2fa`, `tos` or `other`.
Each service+kind pair has at most one pending item, and a second add
updates it. Items never hold secrets. Storing a service's key marks its
items done.

The loop:

1. `accounts run`. The agent stores what it can and queues the rest.
2. The owner works through `accounts queue` in one go, in the tabs left
   open.
3. `accounts run` again. Services with keys are skipped and the others
   resume from the logged-in state.
