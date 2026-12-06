<!-- BEGIN:nextjs-agent-rules -->

## This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->

<!-- BEGIN:nextjs-agent-upgrade -->

## Next.js upgrade reminders

Upgrade reminders emitted by this project's installed Next.js CLI during `next dev` or `next build` are part of the `experimental.agentUpgrade` workflow. Follow these reminders' instructions while respecting user instructions declining upgrades.

<!-- END:nextjs-agent-upgrade -->

# llmgate

One Next.js 16.5 app with experimental Go route handlers. Go owns the gateway,
routing, provider/key and admin logic; Next renders the dashboard and forwards
mutations to Go. `README.md` is the product overview; `docs/` holds the API,
configuration, deployment, development and architecture references.
`GLOSSARY.md` is the vocabulary, `PRODUCT.md` the product intent.

## Commands

- `npm install && go mod download` — install JS and Go dependencies.
- `npm run dev` — dev server on `http://localhost:20127` (Turbopack; Go required).
- `npm run build && npm start` — production build and run the
  `.next/standalone` server on port 20127. `next start` is not used because
  `output: "standalone"` is enabled; use `node .next/standalone/server.js`
  directly in a copied deployment.
- `npm run lint` / `npm run lint:fix` — oxlint (`@cloudflare/oxlint-config`, Next.js plugin, `@interfere/landmines`). This is not ESLint.
- `npx tsc --noEmit` — typecheck. There is no npm script for it.
- `npm test` — vitest with `TZ=America/New_York`; only `src/**/*.test.ts` runs.
- `npx vitest run src/lib/session-token.test.ts` — one TypeScript test file.
- `go test ./...` / `go vet ./...` — all Go packages.
- `go test ./internal/catalog -run TestSync -v` — one Go package or test.
- `npm run db:generate` — Drizzle migration after editing `src/db/schema.ts`.
- `npm run db:migrate` — apply migrations without starting the server.
- `npm run reset-password` — generate a new dashboard password and print it.
- `npm run demo:seed` — seed `data/llmgate-demo.db` with demo data; `--force`
  replaces it. Never writes `data/llmgate.db`.

For TypeScript changes run lint, typecheck and `npm test`; add `go test ./...`
for Go changes.

## Toolchain

- Next.js 16.5 with Cache Components and Partial Prefetching. Read the installed
  docs in `node_modules/next/dist/docs/` before using unfamiliar APIs.
- Turbopack only: the Go routes and this config do not support webpack.
- Go 1.24+ (Next requirement; `go.mod` declares 1.26) with CGO disabled. SQLite
  is `modernc.org/sqlite` (pure Go) and `better-sqlite3` (Node).
- TypeScript 7, React 19, Tailwind 4, shadcn/ui on Base UI (not Radix).
- `next dev` and `next build` need Go on `PATH` (or `TURBOPACK_GO`); `npm start`
  runs the already-compiled Go executable from `.next/standalone`.

## Architecture

- `app/**/route.go` are Go handlers enabled by `experimental.goRoutes`: `/v1/*`,
  `/health` and `/admin`. `next dev` recompiles only the edited route and reports
  compile errors in the dev log; `next build` compiles all routes into one
  executable.
- Dashboard server components read through Drizzle. Mutations are Server Actions
  in `src/lib/actions.ts`: zod validate, `requireSession()`, `adminRequest()` to
  the Go `/admin` API, then `revalidatePath`. TypeScript never writes provider or
  client keys directly. The action list and payload shapes live in
  `internal/gateway/admin.go`.
- Runtime settings are DB-backed with env override in
  `internal/gateway/settings.go`; `/settings` edits them through `set-settings`.
  API-key auth can be disabled for loopback only; `internal/gateway/identity.go`
  always enforces a client key for non-local hosts.
- `adminRequest()` calls `GATEWAY_INTERNAL_URL`, defaulting to
  `http://127.0.0.1:20127`.
- Both runtimes open the same SQLite file (`GATEWAY_DB`, default
  `data/llmgate.db`) in WAL with `busy_timeout=5000` and foreign keys. The schema
  source is `src/db/schema.ts`; Go validates it and never creates tables.
  `instrumentation.ts` applies migrations at server start, except during the
  production build phase.
- `proxy.ts` rewrites `/v1/models/{id}` to `/v1/models?id={id}` before Go sees it.
- Provider presets in `src/lib/provider-presets.ts` are dashboard quick-add data;
  the gateway's source of truth is SQLite.

## Local dev gotchas

- Only one `next dev` may run per project directory (lock in `.next`). A second
  start prints the running PID; stop it with `taskkill /PID <pid> /F`.
- Server Actions fail with `ECONNREFUSED 127.0.0.1:20127` when `npm run dev` runs
  on a different port and `GATEWAY_INTERNAL_URL` is unset. Set it to that port,
  or keep the default 20127.
- Run browser/manual tests against a copied database via `GATEWAY_DB=...`; do not
  mutate `data/llmgate.db`.
- First run prints the generated dashboard password in the server log;
  `npm run reset-password` rotates it and the session secret, invalidating every
  dashboard session.
- After editing `src/db/schema.ts`, run `npm run db:generate`; migrations apply on
  the next server start.
- `TRUST_PROXY=true` makes `src/lib/dashboard-url.ts` trust
  `x-forwarded-host`/`x-forwarded-proto` for the dashboard's own URL, the session
  cookie `Secure` flag, and the login lockout's per-source address; otherwise the
  cookie is not marked Secure and login uses a global delay instead of per-source
  locks.
- Budgeted client keys may only use models present in the provider catalog;
  `GATEWAY_CORS_ORIGINS`, `ALLOW_PROVIDER_SERVER_TOOLS` and
  `USAGE_RETENTION_DAYS` and `GATEWAY_DISABLE_API_KEY_AUTH` are documented in
  `docs/configuration.md`.

## Next.js pitfalls here

- Request-time data is read inside `<Suspense>` after `await connection()`.
  A `generateMetadata` that reads the database or `new Date()` must also
  `await connection()` first, or Next throws "unstable value ... while
  prerendering".
- Use the Base UI shadcn primitives in `components/ui`. For `Select`, pass `items`
  and render `<SelectValue />`; the trigger label comes from the items.
- Destructive actions use `components/ui/alert-dialog`; dialogs reset form state
  via a `key={session}` remount. See `providers/[id]/delete-provider-form.tsx`
  and `keys/edit-key-dialog.tsx`.
- `next-env.d.ts` is generated; do not edit it.
- The two `BEGIN/END:nextjs-agent-*` blocks above are rewritten by `next dev`;
  keep them.
