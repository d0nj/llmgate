# API reference

llm:gate exposes OpenAI-, Anthropic- and Responses-compatible endpoints from one
origin. The dashboard runs on the same port, so the base URL is normally
`http://localhost:20127` (or your deployment origin).

## Authentication

Calls to `/v1/*` use a client key when at least one key exists:

```http
Authorization: Bearer sk-llmgate-...
```

Anthropic clients can send the same key as `x-api-key: sk-llmgate-...`.

Client keys are optional for loopback requests. With no keys configured the
gateway accepts local callers, but requests from non-local hosts are rejected
with `401` until a key exists.

`GATEWAY_DISABLE_API_KEY_AUTH=true` (or the equivalent setting at `/settings`)
skips client-key checks for loopback requests only. The setting is ignored for
non-local hosts, including LAN, private, link-local and public addresses. Hosts
such as `localhost`, `*.localhost`, `127.0.0.0/8` and `::1` count as local.

Behind a reverse proxy, set `TRUST_PROXY=true` and forward `X-Forwarded-Host` so
the gateway evaluates the original hostname. If the proxy rewrites the host to a
loopback address without forwarding the original, the gateway cannot distinguish
remote traffic; keep the host intact or leave API-key enforcement on.

## Endpoints

| Method | Path | Format |
| --- | --- | --- |
| `POST` | `/v1/chat/completions` | OpenAI Chat Completions |
| `POST` | `/v1/messages` | Anthropic Messages |
| `POST` | `/v1/messages/count_tokens` | Anthropic token estimate |
| `POST` | `/v1/responses` | OpenAI Responses |
| `GET` | `/v1/models` | Model list |
| `GET` | `/v1/models/{id}` | One model, including provider aliases |
| `GET` | `/health` | Health check |
| `GET` | `/admin` | Current config (dashboard session) |
| `POST` | `/admin` | Mutate config (dashboard session) |
| `OPTIONS` | `/v1/*`, `/health` | CORS preflight |

## Model addressing

Use one of:

- `provider/model` — for example `openai/gpt-6.2-sol`
- a combo name — for example `smart`
- an alias — for example a name mapped to a provider model
- a bare model ID — inferred from the name

Bare IDs use these heuristics: `claude-*` goes to `anthropic`, `gemini-*` to
`gemini`, `gpt-*` and `o3*` to `openai`, `deepseek-*` to `deepseek`, and anything
else to `openai`.

## Examples

OpenAI Chat Completions:

```bash
curl http://localhost:20127/v1/chat/completions \
  -H "Authorization: Bearer $LLMGATE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"openai/gpt-6.2-sol","messages":[{"role":"user","content":"Hello"}]}'
```

Anthropic Messages:

```bash
curl http://localhost:20127/v1/messages \
  -H "x-api-key: $LLMGATE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"anthropic/claude-sonnet-5-5","max_tokens":256,"messages":[{"role":"user","content":"Hello"}]}'
```

OpenAI Responses:

```bash
curl http://localhost:20127/v1/responses \
  -H "Authorization: Bearer $LLMGATE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"openai/gpt-6.2-sol","input":"Hello"}'
```

Streaming is selected by the request (`"stream": true`) and uses SSE. The gateway
keeps the stream alive with a comment every 15 seconds by default.

## Response headers

| Header | Meaning |
| --- | --- |
| `x-llmgate-request-id` | Request identifier, also stored with usage |
| `x-llmgate-attempts` | Number of upstream attempts |
| `x-llmgate-provider` | Provider that answered |
| `x-llmgate-model` | Model that answered |
| `x-llmgate-strategy` | Routing strategy used |
| `x-llmgate-fallback` | Present when a fallback answered |
| `x-llmgate-fallback-from` | Model that failed before the fallback |

## Routing

A combo is a virtual model with an ordered list of members and a strategy.

| Strategy | Selection |
| --- | --- |
| `ordered` / `fallback` | List order |
| `round-robin` | Rotates the list per request |
| `cheapest` | Lowest `inputPrice + outputPrice`; unpriced models skipped |
| `quality` | Highest Artificial Analysis Intelligence Index; unscored skipped |
| `fastest` | Highest measured output speed; unscored skipped |
| `custom` | Filters then sorts by metadata |

`sortBy` accepts `price`, `quality` or `speed`; `sortDesc` only affects price. If
no member qualifies, the request fails with `404`.

Requests have a 2 hour deadline and a 10 minute TTFB timeout per attempt. See
[configuration](configuration.md) to change them.

## Client keys and budgets

Client keys can restrict models and enforce spend and rate limits.

- `allowedModels` accepts exact IDs, combo names, `provider/*` and `*`.
- `monthlyBudgetUsd` is checked per UTC month.
- `rpmLimit` and `tpmLimit` are checked over the last 60 seconds.
- Requests reserve their estimated cost first, so concurrent calls cannot
  overrun a budget. Exceeding a limit returns `429`.
- A key with a monthly budget may only use models present in the provider
  catalog; unlisted pass-through is rejected with `400`.
- Only SHA-512 hashes are stored; the plaintext key is shown once when created.

![Client keys](assets/screenshots/keys.png)

## Gateway behaviour

- Formats pivot through OpenAI: `source → openai → target` and back.
- Provider keys use conversation affinity (`prompt_cache_key`, session headers,
  `user`); otherwise they rotate least-recently-used. Cooling keys are skipped.
- `401`, `402` and `403` lock a key for 10 minutes and rotate. `404` and `406`
  skip the model. `408`, `429` and `5xx` retry once, then rotate. `429` honours
  `Retry-After`.
- Streams are retried before the first content event and can fall through.
  Partial assistant text is continued on the next Claude-format route.
- Upstream redirects are followed only within the same scheme, host and port. A
  cross-origin redirect is refused without cooling the provider key.
- Provider-side tools (Anthropic `web_search`, `code_execution`, `mcp_servers`,
  `container`) are rejected for Claude targets. Set
  `ALLOW_PROVIDER_SERVER_TOOLS=true` to pass them through; their fees are not
  included in `cost_usd` or the monthly budget.
- Every request is recorded in `usage_events` with tokens, cost, latency, route
  and status. Cost uses the answering model's stored per-million-token prices.
  Rows are retained for `USAGE_RETENTION_DAYS` (default 90, minimum 40) and the
  current month is never pruned.
- Prompt and response text is not stored. Provider keys are stored because they
  are sent upstream; client keys are stored as hashes.

## CORS

Browser calls need an explicit allowlist. Set `GATEWAY_CORS_ORIGINS` to a
comma-separated list of exact origins such as
`https://app.example.com,https://admin.example.com`. Preflight requests are
answered for allowed origins only, and `/admin` never sends CORS headers.

## Errors

Errors use the requested API's error shape. Common statuses:

| Status | Cause |
| --- | --- |
| `400` | Invalid request, model not allowed, unlisted model on a budgeted key |
| `401` | Missing or invalid client key |
| `404` | Unknown model, alias or combo, or no qualifying combo member |
| `429` | Budget or RPM/TPM limit exceeded, or upstream rate limit |
| `5xx` | Upstream failure after retries |

The admin API is not a public API. The dashboard calls it with the
session-authenticated server action flow; see
[architecture](architecture.md) for the boundary.
