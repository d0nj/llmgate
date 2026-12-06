# Architecture

llm:gate keeps gateway logic and the dashboard in one deployable app with two
runtimes and one database.

```mermaid
flowchart LR
  C[OpenAI / Anthropic / Responses clients] -->|/v1/* /health| G[Go gateway]
  B[Dashboard browser] -->|SSR + Server Actions| N[Next.js app]
  N -->|session-cookie admin calls| A[Go admin API /admin]
  A --> S[(SQLite WAL)]
  G --> S
  G -->|provider APIs| P[Configured providers]
```

## Runtimes

- **Go route handlers** own `/v1/*`, `/health` and `/admin`. They handle auth,
  translation, routing, retries, key rotation, budgets, usage accounting and
  settings loading.
- **Next.js** renders the dashboard and serves Server Actions. Server Components
  read through Drizzle for dashboard queries. Mutations validate with zod,
  re-check the dashboard session, call the Go admin API and revalidate paths.
- **SQLite** is shared by both runtimes in WAL mode with a busy timeout and
  foreign keys. Drizzle owns the schema; migrations run at server start and Go
  validates the schema without creating tables.

Experimental `goRoutes` lets Go files under `app/**/route.go` serve requests from
the same Next.js server and port. `next dev` compiles the edited route; `next
build` compiles all routes into one executable.

## Request path

1. A client calls `/v1/chat/completions`, `/v1/messages`, `/v1/responses` or a
   model endpoint with a client key (or, for loopback only, without one when no
   keys are configured).
2. The Go gateway authenticates the client key, checks budgets and limits,
   resolves the requested model, alias or combo, and selects a member.
3. The request is translated to the target provider format, sent upstream, and
   the response is translated back to the caller's format.
4. Failures follow the routing policy: retry once where safe, rotate the provider
   key, skip the model or move to the next combo member.
5. Usage is written to `usage_events`; request attempts and errors are recorded
   for diagnostics. Usage retention is pruned daily.

Prompt and response text is never stored. See [API](api.md) for the full
behaviour.

## Admin path

The dashboard never writes provider or client keys directly. A Server Action:

1. validates input with zod,
2. calls `requireSession()`,
3. posts to the Go `/admin` API through `adminRequest()`,
4. calls `revalidatePath()`.

`adminRequest()` targets `GATEWAY_INTERNAL_URL`, which defaults to
`http://127.0.0.1:20127`. The admin API is authenticated by the dashboard session
cookie, rejects cross-origin browser writes and never sends CORS headers.

## Data model

| Table | Contents |
| --- | --- |
| `providers`, `provider_configs`, `provider_keys` | Connected providers, model metadata, upstream keys |
| `aliases` | Friendly model aliases |
| `combos`, `combo_models` | Virtual models and their ordered members |
| `client_keys` | SHA-512 key hashes, scopes, budgets and limits |
| `settings` | Dashboard password hash, session secret and runtime settings |
| `usage_events` | One row per request: tokens, cost, latency, status, route |
| `request_attempts` | Upstream attempts, errors and retry diagnostics |

## Settings precedence

Runtime settings resolve environment first, then the `settings` table, then
defaults. A non-empty environment variable locks the field in the dashboard.
Saving settings invalidates the gateway's settings snapshot so new requests use
the new values. See [configuration](configuration.md).

## Failure model

- Provider keys rotate with conversation affinity, then least-recently-used.
- `401`, `402` and `403` cool a key for 10 minutes.
- `404` and `406` skip the model.
- `408`, `429` and `5xx` retry once, then rotate; `429` honours `Retry-After`.
- Streams retry only before the first content event.
- A combo with no qualifying member returns `404`.

## Constraints

The design targets one self-hosted operator on one machine. SQLite, the
in-process settings snapshot and the single Next.js/Go process are deliberate
simplifications. For horizontal scale you would need shared storage, a shared
settings cache and a stateless gateway, which this project does not provide.
