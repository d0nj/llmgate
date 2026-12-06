# CLI

The `llmgate` npm package runs the server and dashboard without a source
checkout.

```bash
npm install -g llmgate
llmgate
```

The server prints its dashboard URL and first-run password. Data defaults to
`~/.llmgate/llmgate.db`.

## Options

| Option | Description |
| --- | --- |
| `-p, --port <port>` | Port to listen on (default `PORT` or `20127`) |
| `-H, --host <host>` | Bind host (default `127.0.0.1`) |
| `--data-dir <dir>` | Data directory (default `~/.llmgate`) |
| `--db <path>` | SQLite path (default `--data-dir/llmgate.db`) |
| `--no-open` | Do not open the dashboard in a browser |
| `-h, --help` | Show help |
| `-v, --version` | Show the CLI version |

Examples:

```bash
llmgate --port 8080
llmgate --host 0.0.0.0 --port 20127
llmgate --db /var/lib/llmgate/llmgate.db
```

## Environment

The CLI inherits the server environment and sets `GATEWAY_DB`,
`GATEWAY_INTERNAL_URL`, `PORT` and `HOSTNAME` for the child process.

| Variable | Purpose |
| --- | --- |
| `GATEWAY_DB` | SQLite path; overrides `--data-dir/llmgate.db` |
| `GATEWAY_INTERNAL_URL` | Server Action admin URL; defaults to the local port |
| `TRUST_PROXY` | `true` behind a trusted reverse proxy |
| `GATEWAY_CORS_ORIGINS` | Browser origins allowed to call `/v1` |
| `LLMGATE_DATA_DIR` | Data directory; overrides `~/.llmgate` |
| `LLMGATE_BUNDLE_BASE` | Bundle mirror base; serves `v<version>/llmgate-<version>-<platform>-<arch>.tar.gz` |

## Platform

The CLI downloads a prebuilt server bundle on first run. Bundles are published
for Linux x64 (glibc) and Windows x64; `package.json` declares
`os: ["linux", "win32"]` and `cpu: ["x64"]`. Node.js 22 or newer is required.
The CLI rejects musl at startup. macOS, arm64 and musl are not supported; use
the Docker image or build from source:

```bash
npm install
go mod download
npm run build
npm start
```

## Reverse proxy

Run the CLI with `--host 0.0.0.0` (or a specific interface) and set
`TRUST_PROXY=true`. Forward `x-forwarded-host` and `x-forwarded-proto` so the
dashboard URL, session cookie and API-key host policy see the original host.

## Docker

The Docker image contains the same server and is the better choice when you do
not want a Node.js runtime on the host:

```bash
docker run -d --name llmgate \
  -p 20127:20127 \
  -v llmgate-data:/data \
  ghcr.io/d0nj/llmgate:latest
docker logs llmgate
```
