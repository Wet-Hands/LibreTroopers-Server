# LibreTroopers-Server

Free and Open Source server for the LibreTroopers ecosystem. This is what the client connects to for information on a space-war.

A GM runs one `libretroopers-server` binary to host a galaxy. It owns the war, the players, matchmaking and the web UI (a public war map plus a GM admin panel). It never carries mission gameplay traffic: squads connect to each other directly, and the server only matches them, relays connection setup and checks the results they report.

> **Status:** early skeleton. The server starts, creates its key and database, serves the galaxy manifest, `/healthz` and a placeholder web UI. The war, auth, lobbies and missions are still to be built.

## Quick start

Requirements: Go 1.26+, Node 22.17+.

```bash
cp config.example.toml config.toml   # optional: without it, defaults are used
make run
```

Then open http://localhost:8080. On first start the server generates `data/server_key.pem`. **Back it up**: if it is lost, every player sees a changed-key warning.

Make yourself the first GM (your key fingerprint comes from the launcher):

```bash
./bin/libretroopers-server gm add <fingerprint>
```

## Commands

| Command | What it does |
| --- | --- |
| `serve` | Run the server |
| `migrate` | Bring the database schema up to date and exit (`serve` does this too) |
| `gm add <fingerprint>` | Make a player a GM. The first GM can only be created this way |
| `backup [-o dir]` | Write a consistent database snapshot, the server key and the config to `dir` |
| `version` | Print the version |

Every command except `version` takes `-config <file>` (default `config.toml`).

## Configuration

One TOML file (see [`config.example.toml`](config.example.toml)). Any key can be overridden with an environment variable named `LIBRETROOPERS_<SECTION>_<KEY>`, for example `LIBRETROOPERS_WAR_TICK_MINUTES=10`. Lists are comma-separated.

SQLite is the only database for now. `database.driver` exists so that others can be added later without changing the config format.

## Docker

```bash
docker build -t libretroopers-server .
docker run -p 8080:8080 \
  -v "$PWD/config.toml:/var/lib/libretroopers/config.toml:ro" \
  -v libretroopers-data:/var/lib/libretroopers/data \
  libretroopers-server
```

The Compose setup (server, coturn, Caddy) and the Helm chart live in the separate deploy repository.

## Layout

```
cmd/libretroopers-server/   main: commands, config, wiring, startup
api/openapi.yaml            REST contract (source of truth; Go types are generated)
internal/
  api/          REST handlers (implements the generated interface)
  ws/           WebSocket hub: sessions, subscriptions, fan-out
  auth/         challenges, tokens, registration modes, OIDC
  players/      profiles, progression, probation
  war/          galaxy state, tick loop, events, major orders
  ruleset/      load, validate, hash, serve the ruleset
  lobby/        matchmaking, lobby state, signaling relay
  missions/     tickets, result reports, validation
  moderation/   bans, shared ban lists, audit log
  turn/         short-lived TURN credentials for coturn
  store/        migrations, sqlc queries, transactions
  config/       config file and environment overrides
  serverkey/    the galaxy's signing key
  ops/          /healthz (and /metrics later)
web/            SvelteKit app, built and embedded in the binary
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development workflow.

## License

[MIT](LICENSE)
