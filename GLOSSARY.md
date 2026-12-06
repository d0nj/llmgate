# llmgate

A single-operator gateway that exposes configured AI providers and models behind one OpenAI/Claude-compatible endpoint, with routing, keys, budgets and usage.

## Language

**Provider**:
An upstream AI service that llmgate can call, identified by a stable ID such as `openai`.
_Avoid_: vendor, integration, backend

**Provider key**:
A credential llmgate uses to authenticate to a **Provider**.
_Avoid_: upstream key, account

**Provider directory**:
The static list of known **Providers** shown before a connection exists, including display label, color and key URL.
_Avoid_: preset list, catalog

**Provider view**:
The merged dashboard representation of a **Provider**, combining its directory entry with connection state, key status and persisted **Models**.
_Avoid_: provider page, catalog entry

**Model**:
A model exposed by a **Provider**, with an upstream ID, pricing, limits, capabilities and benchmark metadata.
_Avoid_: engine, deployment

**Model catalog**:
The set of **Models** persisted for a **Provider**, together with the metadata llmgate has merged into them.
_Avoid_: registry, model list

**Manual override**:
A **Model** state that makes the operator's stored metadata authoritative, skips sync enrichment, and keeps the **Model** when upstream stops listing it.
_Avoid_: pinned

**Combo**:
A virtual **Model** ID that resolves to an ordered list of member **Models** under a routing strategy.
_Avoid_: pool, group, alias

**Route**:
The resolved upstream choice for a request: a **Provider**, a **Model**, an endpoint and a target format.
_Avoid_: target, upstream

**Endpoint plan**:
The complete upstream request destination for a **Route**: URL, headers, authentication and target format.
_Avoid_: request config, connection

**Client key**:
A bearer credential that grants access to the gateway and may carry model, budget and rate limits.
_Avoid_: API key, token (ambiguous with model tokens)

**Admin password**:
The single operator credential for the dashboard and admin commands. It is generated
on first run, printed in the server log and changed from System.
_Avoid_: master key, root key

**Session secret**:
The random SQLite value that signs dashboard session cookies. It is separate from the
**Admin password**, so changing the password does not invalidate existing sessions.
_Avoid_: JWT secret, cookie key

**Stream heartbeat**:
An SSE comment written during upstream silence, before and after content, so clients
and proxies do not close a long-running stream.
_Avoid_: keepalive, ping

**Continuation**:
Resuming a broken but partially delivered assistant text on another route, using an
assistant prefill where the model supports it and an assistant turn plus continuation
instruction otherwise, then splicing the new deltas into the same response.
_Avoid_: retry, replay

## Usage

**Usage event**:
One recorded gateway request, with its **Route**, status, token counts and cost.
_Avoid_: log, request record

**Usage report**:
The aggregated view of **Usage events** over a named period.
_Avoid_: stats, analytics, dashboard

**Period**:
A named **Usage report** window: Today, 24h, 7D, 30D, 60D or All.
_Avoid_: range, timeframe

**Token normalization**:
The single mapping from an upstream usage payload to prompt, completion, cached and cache-write token counts.
_Avoid_: token counting, usage parsing

**Intelligence index**:
The Artificial Analysis Intelligence Index used to compare **Models**.
_Avoid_: quality score, IQ
