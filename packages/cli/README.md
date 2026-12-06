# llmgate

Run the [llm:gate](https://github.com/d0nj/llmgate) server and dashboard from the
command line.

```bash
npm install -g llmgate
llmgate
```

The dashboard opens at `http://localhost:20127`. The first run downloads the
server bundle for your platform; later runs use the cached bundle. The first
server start creates `~/.llmgate/llmgate.db` and prints a dashboard password.
Change it at `/settings`.

```bash
llmgate --port 8080 --host 0.0.0.0
llmgate --data-dir ./data
llmgate --db ./data/llmgate.db
llmgate --no-open
```

## Platforms

Prebuilt server bundles are published for:

- `linux-x64` (glibc)
- `win32-x64`

Node.js 22 or newer is required. macOS and other architectures are not
supported by the npm CLI; use the Docker image or build from source.

## Options

| Option | Description |
| --- | --- |
| `-p, --port <port>` | Port (default `PORT` or `20127`) |
| `-H, --host <host>` | Bind host (default `127.0.0.1`) |
| `--data-dir <dir>` | Data directory (default `~/.llmgate`) |
| `--db <path>` | SQLite path (default `--data-dir/llmgate.db`) |
| `--no-open` | Do not open the dashboard in a browser |
| `-h, --help` | Show help |
| `-v, --version` | Show the version |

Environment: `GATEWAY_DB`, `GATEWAY_INTERNAL_URL`, `TRUST_PROXY`,
`GATEWAY_CORS_ORIGINS`, `LLMGATE_DATA_DIR`, `LLMGATE_BUNDLE_BASE`.

Behind a reverse proxy, run with `--host 0.0.0.0` and `TRUST_PROXY=true`, and
forward the original host and protocol headers.
