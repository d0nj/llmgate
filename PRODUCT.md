# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

One self-hosted operator who runs a personal or lab AI gateway from a desktop browser. They configure providers and keys, define routing, issue scoped client keys, and check spend and traffic. There is no multi-tenant admin team, public sign-up, or customer-facing account surface.

## Product Purpose

llmgate is an OpenAI- and Claude-compatible AI gateway. It exposes configured upstream providers behind one endpoint, translates between OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, and Gemini formats, routes each request by strategy, and records token, cost, latency, and outcome data. Success means the operator can connect providers, route traffic, and account for usage without touching the database or deploying a second service.

## Positioning

A single-operator control plane in one deployable app: provider definitions and models live in SQLite, Go route handlers do the gateway work while Next.js Server Components and Server Actions run the dashboard, and routing can choose by price, measured speed, or the Artificial Analysis Intelligence Index. The dashboard is the only administrative surface. The gateway accepts loopback callers until the operator creates client keys; non-local hosts always require a key.

## Operating Context

- Self-hosted on a machine the operator controls; the database is `data/llmgate.db` (override with `GATEWAY_DB`), using SQLite WAL with migrations applied at server start.
- First run generates the admin password, prints it in the server log, and stores only its bcrypt hash. The operator signs in and changes it from Settings.
- Provider definitions, provider keys, client keys, aliases, combos, settings, and usage records are managed through the dashboard; the same operations exist as Go admin actions.
- Provider and model metadata is synced from each provider's `GET /models` endpoint and enriched from models.dev; scores and measured speed come from Artificial Analysis when that key is configured.
- The operator checks usage across Today, 24h, 7D, 30D, 60D, and All periods, with hourly or daily buckets as appropriate.

## Capabilities and Constraints

- Routes: `/`, `/providers`, `/providers/[id]`, `/routing`, `/keys`, `/usage`, `/system`; `/login` is the unauthenticated entry.
- Gateway endpoints: `/v1/chat/completions`, `/v1/messages`, `/v1/messages/count_tokens`, `/v1/responses`, `/v1/models`, `/v1/models/{id}`, `/health`, and the `/admin` config API.
- Routing strategies: ordered/fallback, round-robin, cheapest, quality, fastest, and custom filters over price, quality, context window, capabilities, and sort order.
- Dashboard authentication is a signed, httpOnly, 24-hour session cookie. Five failed sign-ins lock that client out for 30 seconds, doubling up to 30 minutes.
- Client keys are optional for loopback callers; every non-local host always requires a key. Only SHA-512 hashes are stored, and budgets, RPM, and TPM are enforced before dispatch.
- Gateway business logic stays in Go. Server Actions validate with zod, re-check the session, call the Go `/admin` API, and revalidate paths; they never write provider or client keys directly.
- Next.js 16.5 app with Go 1.24+ route handlers, Drizzle over SQLite, shadcn/ui on Base UI, Recharts, and Tailwind CSS. No separate frontend backend.
- The redesign keeps every route and workflow working, keeps light and dark themes first-class, and continues building on the existing shadcn/ui primitives.
- Streaming, retries, key affinity, cooldowns, fallback, and usage accounting behavior in the README is product behavior, not decorative copy.

## Brand Commitments

- The product name is llmgate.
- The chosen visual direction is the category standard, played straight: neutral control-plane craft, conventions at full fidelity, no themed visual world. The decision sketch at `.impeccable/mocks/decision/canon.html` is the composition bar until the user names two or three reference products.
- Provider logos come from LobeHub Icons under MIT.
- Model scores and measured output speed are attributed to Artificial Analysis; model metadata enrichment comes from models.dev.
- The glossary in `GLOSSARY.md` defines the product's language and preferred terms.

## Evidence on Hand

- `docs/api.md`, `docs/configuration.md` and `docs/architecture.md` are the factual source for endpoints, admin actions, routing and gateway behavior.
- `GLOSSARY.md` records the product vocabulary and terms to avoid.
- `src/lib/provider-presets.ts` holds the provider directory; `public/providers/` holds real provider SVG logos.
- Live dashboard data comes from the SQLite database; there are no invented testimonials, customer counts, benchmarks, or pricing claims.

## Product Principles

1. The operator's live configuration is the source of truth; the UI reports stored state rather than implying it.
2. One deployable app, one operator: setup, routing, and accounting stay in one control plane.
3. Gateway behavior stays in Go; the dashboard orchestrates and reports it.
4. Use the glossary's terms consistently, even when rewriting interface copy.
5. Keep every existing route and workflow available through the redesign.
