# Development

## Prerequisites

- Node.js with npm
- Go 1.26+ with CGO disabled
- SQLite (bundled through `better-sqlite3` and `modernc.org/sqlite`)

## Setup

```bash
npm install
go mod download
npm run dev
```

The dev server runs on `http://localhost:20127` with Turbopack and the
experimental Go routes. Only one `next dev` can run per project directory; the
lock lives in `.next`. A second start prints the running PID, which you can stop.

The database defaults to `data/llmgate.db`; override it with `GATEWAY_DB`. The
first start prints a dashboard password in the server log.

## Demo data

A demo database makes the dashboard and screenshots useful without touching your
real data:

```bash
npm run demo:seed
GATEWAY_DB=data/llmgate-demo.db npm start
```

Sign in with `llmgate-demo`. The seed script refuses to write to
`data/llmgate.db`; pass `--force` to replace an existing demo database.

The demo seeds five providers, 17 current models, four combos, four client keys
and 60 days of usage. Screenshots in `docs/assets/screenshots` were captured from
this data at 1440 px width and 2× scale in light and dark themes.

## Checks

```bash
npx tsc --noEmit
npm test
npm run lint
go test ./...
go vet ./...
npm run build
npm start
```

`npm test` runs Vitest with `TZ=America/New_York` over `src/**/*.test.ts`.
Add `go test ./...` for Go changes and `npm run build` when touching routes,
Server Components or route handlers.

Useful single-target commands:

```bash
npx vitest run src/lib/provider-view.test.ts
go test ./internal/gateway -run TestRuntimeSettings -v
go test ./internal/catalog -run TestSync -v
```

## Continuous integration

`.github/workflows/ci.yml` runs on pull requests and manual dispatches. It
typechecks, lints, runs the Vitest and Go suites, seeds a temporary demo
database, produces and verifies standalone production builds on Linux and
Windows, and stages and verifies the CLI server bundle for each.
`.github/workflows/docker.yml` builds and smoke-tests the image when the
Dockerfile changes; the release workflow is the only place that pushes it.
`.github/dependabot.yml`
checks npm (root and `packages/cli`), Go modules, GitHub Actions and Docker base
images monthly.

## Releases

`.github/workflows/release.yml` runs on pushes to `main` and `dev` and manual
dispatches. It typechecks, lints, and runs the Vitest and Go suites before
semantic-release. Commits must follow Conventional Commits: `feat` bumps minor,
`fix`, `perf` and `revert` bump patch. Stable releases are cut from `main`;
`dev` produces prereleases. `.github/workflows/open_pull_request.yml` opens a
`dev` → `main` pull request when `dev` has commits; merge it to cut a stable
release.

A release updates `CHANGELOG.md` and the `packages/cli` package metadata,
publishes the `llmgate` npm CLI, creates a GitHub release, pushes the Docker image to
`ghcr.io/<owner>/llmgate`, and uploads per-platform server bundles for the CLI.
Stable images are tagged `latest` and the release version; prereleases are
tagged `dev` and the version. The Docker image targets `linux/amd64`; the CLI
downloads Linux x64 or Windows x64 bundles. macOS, arm64 and musl use the source
build or Docker.

Publishing uses npm trusted publishing from GitHub Actions. On npmjs.com, add a
GitHub Actions trusted publisher for `llmgate` with owner `d0nj`, repository
`llmgate`, workflow `release.yml`, and permission to publish. No `NPM_TOKEN` is
required. If the npm name is taken, change `packages/cli/package.json` before
releasing. If `main` is protected, allow the release token to push the version
commit or use a PAT with `persist-credentials: false`.

Docker publishing needs `packages: write` for the workflow token. Attach the
package to the repository in GHCR settings if GitHub does not link it
automatically, and set the package visibility to public so users can pull
`ghcr.io/<owner>/llmgate` without `docker login`.

## Project layout

| Path | Purpose |
| --- | --- |
| `app/**/route.go` | Go route handlers for `/v1`, `/health` and `/admin` |
| `app/(dashboard)` | Dashboard pages and Server Components |
| `src/lib/actions.ts` | Server Actions: validate, require session, call the admin API |
| `internal/gateway` | Gateway request handling, routing, admin API, settings |
| `internal/store` | SQLite access for providers, keys, combos and usage |
| `internal/catalog` | Provider model metadata sync |
| `src/db/schema.ts` | Drizzle schema; source of truth for the database |
| `drizzle/` | Generated migrations |
| `packages/cli` | Published npm launcher that downloads platform server bundles |
| `Dockerfile` | Multi-stage image build for the release |
| `scripts/seed-demo.mjs` | Demo data generator |
| `docs/assets` | Banner and screenshots used by the docs |

## Adding a provider preset

Presets in `src/lib/provider-presets.ts` are dashboard quick-add data and
catalog defaults. The gateway's source of truth is SQLite: a connected provider
is a row in `providers` plus a JSON config in `provider_configs`. When adding a
preset, keep its model IDs and prices aligned with the provider's current API.

Custom OpenAI-compatible endpoints can be added from the Providers page without
a preset.

## Architecture and decisions

- [Architecture](architecture.md) explains the two runtimes, the admin path and
  the data model.
- [API](api.md) covers gateway behaviour.
- [Configuration](configuration.md) lists environment variables and runtime
  settings.
- [ADRs](adr/) record durable design decisions.
