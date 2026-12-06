# Configuration

llm:gate has two configuration layers:

1. **Environment variables** for deployment concerns and optional overrides.
2. **Runtime settings** stored in SQLite and edited at `/settings`.

A non-empty environment variable overrides the stored value and locks that field
in the dashboard. Clearing the variable hands control back to SQLite.

## Runtime settings

`/settings` edits request and stream limits, CORS, provider-tool policy, usage
retention and the dashboard password. Runtime values apply to the next request;
retention changes apply on the next daily prune.

![Settings](assets/screenshots/settings.png)

Most fields show the effective value. If an environment variable is set, the
field is disabled and names the variable that owns it.

| Setting | Default | Environment override |
| --- | --- | --- |
| Request timeout | `2h0m0s` | `GATEWAY_REQUEST_TIMEOUT` |
| TTFB timeout | `10m0s` | `GATEWAY_TTFB_TIMEOUT` |
| Stream idle timeout | `0s` (off) | `GATEWAY_STREAM_IDLE_TIMEOUT` |
| Stream heartbeat | `15s` | `GATEWAY_STREAM_HEARTBEAT_INTERVAL` |
| Max attempts | `8` | `GATEWAY_MAX_ATTEMPTS` |
| CORS origins | empty | `GATEWAY_CORS_ORIGINS` |
| Provider server tools | rejected | `ALLOW_PROVIDER_SERVER_TOOLS` |
| Usage retention | `90` days | `USAGE_RETENTION_DAYS` |
| API key auth | required | `GATEWAY_DISABLE_API_KEY_AUTH` |

Durations use Go duration strings (`2h`, `10m`, `15s`, `0s`). Retention is clamped
to 40–3650 days. CORS origins are exact origins; an empty list sends no CORS
headers, and `/admin` never sends them.

**API key auth.** Setting API key auth to “Disabled locally” skips client-key
checks for `localhost`, `*.localhost`, `127.0.0.0/8` and `::1`. Every other host,
including LAN and private addresses such as `192.168.1.10`, `10.0.0.5`,
`172.16.0.5`, link-local and public names, always requires a valid key. The
disable setting cannot relax those hosts. With no client keys configured, local
requests are open and non-local requests are rejected. When auth is disabled
locally, local requests are anonymous, so key scopes, budgets and rate limits do
not apply to them.

## Environment variables

### Core

| Variable | Purpose |
| --- | --- |
| `GATEWAY_DB` | SQLite path (default `data/llmgate.db`) |
| `GATEWAY_INTERNAL_URL` | Where Server Actions reach the Go `/admin` API (default `http://127.0.0.1:20127`) |
| `TRUST_PROXY` | `true` to trust `x-forwarded-host` and `x-forwarded-proto` from a reverse proxy |
| `TURBOPACK_GO` | Go executable used by `next dev` and `next build` |

### Gateway limits

| Variable | Purpose |
| --- | --- |
| `GATEWAY_REQUEST_TIMEOUT` | Total request deadline |
| `GATEWAY_TTFB_TIMEOUT` | Time to first byte, per attempt |
| `GATEWAY_STREAM_IDLE_TIMEOUT` | Stream idle detection (`0` disables it) |
| `GATEWAY_STREAM_HEARTBEAT_INTERVAL` | SSE keep-alive interval (`0` disables it) |
| `GATEWAY_MAX_ATTEMPTS` | Maximum upstream calls per request (default 8) |
| `GATEWAY_CORS_ORIGINS` | Comma-separated origins allowed to call `/v1` from browsers |
| `ALLOW_PROVIDER_SERVER_TOOLS` | `true` to pass Anthropic server tools through instead of rejecting them |
| `USAGE_RETENTION_DAYS` | Usage and attempt retention in days (default 90, minimum 40; the current month is kept) |
| `GATEWAY_DISABLE_API_KEY_AUTH` | `true` skips client-key checks for loopback requests only; non-local hosts always require a key |

### Metadata

| Variable | Purpose |
| --- | --- |
| `MODELS_DEV_URL` | Override the models.dev endpoint used for model metadata |
| `ARTIFICIAL_ANALYSIS_API_KEY` | Enables the Intelligence Index and measured output speed |
| `ARTIFICIAL_ANALYSIS_URL` | Override the Artificial Analysis base URL |

## Database

The default database is `data/llmgate.db`. The directory is created when the
server starts, and Drizzle migrations are applied automatically. The same SQLite
file is opened by both runtimes in WAL mode with `busy_timeout=5000` and foreign
keys enabled. `src/db/schema.ts` is the schema source; Go validates the schema
and never creates tables.

Run migrations without starting the server:

```bash
npm run db:migrate
```

After changing `src/db/schema.ts`:

```bash
npm run db:generate
```

Do not point two app instances at the same database file. Use one process per
SQLite database.

## Dashboard URL and proxies

`src/lib/dashboard-url.ts` builds the dashboard's own URL for copied endpoints,
the session cookie and login lockout.

- Without `TRUST_PROXY`, the request host is used and the cookie is not marked
  `Secure`.
- With `TRUST_PROXY=true`, `x-forwarded-host` and `x-forwarded-proto` are trusted.
  The cookie is marked `Secure` when the forwarded protocol is HTTPS, and login
  lockout applies per forwarded source address.

Only enable it when every request reaches the app through a proxy you control.

## Local development

See [development](development.md) for commands, tests and demo data. For
deployment, see [deployment](deployment.md).
