# Contributing

## Setup

You need Go 1.26+ and Node 22.17+. A C compiler is needed only to regenerate the database code (sqlc).

```bash
make all     # build the web UI, then the server into bin/
make check   # what CI runs: regenerate code, lint, test
```

Day to day:

| Task | Command |
| --- | --- |
| Run the server | `make run` |
| Web UI with hot reload | `cd web && npm run dev` (forwards API calls to a server on :8080) |
| Go tests | `make test` |
| Lint | `make lint` (needs [golangci-lint](https://golangci-lint.run) v2) |

## Generated code

Generated files are committed, and CI fails if they are out of date. After changing either source, run `make generate` and commit the result.

| Source | Generates | Tool |
| --- | --- | --- |
| `api/openapi.yaml` | `internal/api/api.gen.go` | oapi-codegen |
| `internal/store/migrations/*.sql`, `internal/store/queries/*.sql` | `internal/store/db/` | sqlc |

The web UI's TypeScript types for the admin API (`web/src/lib/admin/types.ts`) are written by hand, because the type generator doesn't support the TypeScript version the web UI uses yet. Update them when you change an admin schema in `api/openapi.yaml`; `npm run check` catches most mismatches in the pages that use them.

## Database changes

- Add a new numbered file in `internal/store/migrations/` (goose format, with `-- +goose Up` and `-- +goose Down`). Never edit a migration that has been released.
- Migrations run automatically on start. The server refuses to start on a database migrated by a newer version.
- Write queries in `internal/store/queries/` and run `make generate`.

## Changing the ruleset format

The schemas in `schemas/ruleset/v1/` are a contract with the client and launcher. Adding an optional field is fine; renaming or removing one, or making one required, needs a new format version (`libretroopers-ruleset/2`). Checks the schemas can't express, such as references between files, live in `internal/ruleset/parse.go`. Keep `rulesets/example` valid; its tests load it.

## Rules the design depends on

- Only `internal/war` changes war state, and only inside the tick or a GM action that is written to `audit_log`.
- The tick runs in one goroutine and commits in one transaction. Don't add locks to war state; send work to the tick instead.
- Every GM and moderation action writes an `audit_log` row.
- The server never inspects WebRTC signaling payloads; it only relays them between members of the same lobby.

## Pull requests

Keep each pull request to one area (one package where possible), include tests, and make sure `make check` passes.
