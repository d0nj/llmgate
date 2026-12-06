# Deployment

llm:gate is one Node.js process that also runs compiled Go route handlers. The
dashboard, the gateway (`/v1/*`, `/health`) and the admin API all listen on the
same port (`20127` by default).

## Build and run

Prerequisites:

- Node.js with npm
- Go 1.26+ with CGO disabled (needed for `next build`)
- A writable directory for SQLite

```bash
npm ci
go mod download
npm run build
npm start
```

The server listens on `http://localhost:20127`. On the first run it creates the
database, applies migrations and prints a generated dashboard password to the
server log. Sign in and change it at `/settings`. `output: "standalone"` is
enabled, so `npm start` runs `.next/standalone/server.js`; `next start` is not
supported for this configuration.

For a reverse-proxied deployment, set `TRUST_PROXY=true` and forward
`x-forwarded-host` and `x-forwarded-proto`. See
[configuration](configuration.md#dashboard-url-and-proxies).

## Standalone output

`next build` produces a self-contained deployment in `.next/standalone`, including
the compiled Go routes and a minimal `server.js`. `public` and `.next/static` are
copied in by the `postbuild` script, so the folder is ready to run.

```bash
npm ci
go mod download
npm run build
cd .next/standalone
PORT=20127 HOSTNAME=0.0.0.0 node server.js
```

The standalone output targets the operating system and architecture of the build
host. Production needs Node.js but does not need Go, `node_modules` from the
repository or the Next.js CLI. Set the runtime environment (`GATEWAY_DB`,
`GATEWAY_INTERNAL_URL`, `TRUST_PROXY`, secrets) when starting `server.js`.

The default SQLite path is relative to the process working directory. When you
start from inside `.next/standalone`, either create a `data` directory there or
set `GATEWAY_DB` to an absolute path. `.env.local` is not copied into standalone
output; pass its runtime values as environment variables.

`npm run start:standalone` runs the same server from the repository on port
20127.

## Docker

The release image is published to GHCR:

```bash
docker run -d --name llmgate \
  -p 20127:20127 \
  -v llmgate-data:/data \
  ghcr.io/d0nj/llmgate:latest
docker logs llmgate
```

The first password is printed in the container log. The image runs as the `node`
user (UID 1000), stores SQLite in `/data`, and defaults to
`GATEWAY_DB=/data/llmgate.db` and `GATEWAY_INTERNAL_URL=http://127.0.0.1:20127`.
For a bind mount, give UID 1000 write access to the host directory. For a reverse
proxy, pass `-e TRUST_PROXY=true` and forward the original host and protocol.

Stable images are tagged `latest` and `<version>`; `dev` prereleases use the
`dev` tag. The image currently targets `linux/amd64`; use the source build for
other platforms.

The same server is available as the `llmgate` npm CLI:

```bash
npm install -g llmgate
llmgate --host 0.0.0.0
```

The npm CLI supports Linux x64 and Windows x64, downloading the matching server
bundle on first run. It stores data in `~/.llmgate` by default; see
[CLI](cli.md).

## Reverse proxy

Terminate TLS at the proxy and forward all paths, including `/v1`, `/admin` and
the dashboard. Streaming responses must not be buffered.

Caddy:

```caddyfile
gateway.example.com {
  reverse_proxy 127.0.0.1:20127
}
```

Nginx:

```nginx
server {
  listen 443 ssl;
  server_name gateway.example.com;

  location / {
    proxy_pass http://127.0.0.1:20127;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_buffering off;
    proxy_read_timeout 7200s;
    proxy_send_timeout 7200s;
  }
}
```

`proxy_read_timeout` must be at least the gateway request timeout. The default
request deadline is 2 hours, so a shorter proxy timeout will cut long streams.

## systemd

```ini
[Unit]
Description=llm:gate
After=network.target

[Service]
Type=simple
User=llmgate
WorkingDirectory=/opt/llmgate
EnvironmentFile=/etc/llmgate.env
ExecStart=/usr/bin/npm start
Restart=on-failure
RestartSec=5
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
```

`/etc/llmgate.env` can contain deployment settings such as:

```dotenv
GATEWAY_DB=/var/lib/llmgate/llmgate.db
GATEWAY_INTERNAL_URL=http://127.0.0.1:20127
TRUST_PROXY=true
```

Run the build as the service user so the compiled Go executable and `.next`
directory are readable by the service.

## Data and backups

SQLite is the only state. Persist the database directory and keep it on local
disk; WAL mode is not suitable for network filesystems.

To back up safely:

```bash
sqlite3 /var/lib/llmgate/llmgate.db ".backup '/var/backups/llmgate.db'"
```

Or stop the service and copy `llmgate.db`, `llmgate.db-wal` and `llmgate.db-shm`
together. Copying only the main file while the server is running can lose recent
transactions.

## Upgrades

```bash
systemctl stop llmgate
sqlite3 "$GATEWAY_DB" ".backup '/var/backups/llmgate-$(date +%F).db'"
npm ci
go mod download
npm run build
systemctl start llmgate
```

Migrations run at startup. The dashboard password and session secret stay in the
database unless you rotate them.

## Health checks

```bash
curl -fsS http://127.0.0.1:20127/health
```

Use `/health` for liveness checks. It is served by the Go gateway and does not
require a client key.

## Operational constraints

- **One process per database.** SQLite and the in-process settings cache assume a
  single app instance. Do not run multiple replicas against the same file.
- **No horizontal scaling.** There is no Redis, queue or shared storage layer.
- **Single-operator model.** There is no multi-tenant sign-up, role model or
  customer account surface.
- **Prompt text is not stored.** Usage rows contain tokens, cost, latency, route
  and outcome only.

## Security checklist

- [ ] Change the generated dashboard password and keep it out of shell history.
- [ ] Serve the dashboard over HTTPS.
- [ ] Create at least one client key before exposing `/v1`; without keys the
      gateway only accepts loopback callers.
- [ ] Keep API key auth required unless you need local development without keys.
      Disabling it cannot relax non-local hosts.
- [ ] Keep the SQLite file readable only by the service user.
- [ ] Set `TRUST_PROXY=true` only behind a proxy that overwrites forwarded headers.
- [ ] Configure `GATEWAY_CORS_ORIGINS` for browser clients.
- [ ] Leave provider server tools disabled unless you need them; their fees are
      not included in recorded cost.
- [ ] Restrict inbound ports to the proxy and keep the admin/dashboard routes
      behind the dashboard session.
