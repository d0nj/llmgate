# Stable provider IDs in public model names

Public model IDs use the provider's stable ID (`openai/gpt-6.2-sol`), not its display label. The label lives in `displayName`; provider aliases resolve alongside the stable ID.

## Considered Options

- **Keep the display label as the public prefix**: friendlier at first, but renaming a label silently changes every public model ID.
- **Rewrite stored provider configs**: clean storage, but breaks existing callers and needs a data migration.
- **Stable ID plus alias resolution**: chosen. Public IDs stay fixed and aliases keep resolving.

## Consequences

`/v1/models` and model lookup always emit the provider ID. A provider's `alias` resolves too; new connections store the provider ID as `alias` and the label as `displayName`.
