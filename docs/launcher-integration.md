# Connecting the launcher to a war server

This is what the Godot launcher needs to join a galaxy: read its manifest, download its ruleset, log in with the player's key, and read the player's profile and the war. [`godot/galaxy_client.gd`](godot/galaxy_client.gd) does all of it and can be copied into the launcher.

> The GDScript client follows the Godot 4 API but has not yet been run in Godot. The server side of every step is covered by tests that sign exactly as Godot's `Crypto` class does (RSA, PKCS #1 v1.5, SHA-256). Please report anything that doesn't match.

The API contract is [`api/openapi.yaml`](../api/openapi.yaml). The ruleset format is defined by the JSON Schemas in [`schemas/ruleset/v1`](../schemas/ruleset/v1).

## Running a server to test against

```bash
make all
./bin/libretroopers-server serve
```

That serves the example galaxy at http://localhost:8080 with registration set to `approval`. For quicker testing, open registration with an environment variable:

```bash
LIBRETROOPERS_GALAXY_REGISTRATION=open ./bin/libretroopers-server serve
```

The admin panel at http://localhost:8080/admin does all of this (log in with `libretroopers-server admin link`). The same things from the command line, in another terminal while the server is running:

| To test | Run |
| --- | --- |
| Invite mode | `libretroopers-server invite create -uses 5` prints a code |
| Approval mode | `libretroopers-server player list -pending`, then `player approve <fingerprint>` |
| A GM account | `libretroopers-server gm add <fingerprint>` |
| The map updating | `libretroopers-server planet set ochre -liberation 60` or `-owner coalition` |
| Your own galaxy | `libretroopers-server ruleset check <folder>`, then set `ruleset.path` |

## The flow

```
launcher                                   war server
   │  GET /.well-known/libretroopers.json     │
   │─────────────────────────────────────────▶│  manifest: server_key, ruleset, registration
   │  GET /ruleset/<version>.zip (if new)     │
   │─────────────────────────────────────────▶│  check SHA-256 against the manifest
   │  POST /api/v1/auth/challenge             │
   │─────────────────────────────────────────▶│  nonce (60 s, single use)
   │  POST /api/v1/auth/verify  (signed)      │
   │─────────────────────────────────────────▶│  session token (24 h)
   │      └ 404 not_registered: new challenge, then POST /api/v1/auth/register
   │  GET /api/v1/me, GET /api/v1/war         │
   │─────────────────────────────────────────▶│  Authorization: Bearer <token>
```

### 1. Manifest

`GET /.well-known/libretroopers.json` returns the galaxy's name, registration mode, `server_key`, ruleset version, hash and download path, and `required_mods` (always empty for now).

Store `server_key` the first time the player joins a galaxy. If a later manifest shows a different key, warn the player before continuing: either the GM lost their key or someone is impersonating the galaxy.

### 2. Ruleset

Cache rulesets by their `sha256`. If the manifest's hash isn't cached, download `ruleset.url` (a path relative to the galaxy's URL) and compare the SHA-256 of the downloaded bytes with the manifest's. Godot's `ZIPReader` can read the archive.

The archive holds `ruleset.json`, `factions.json`, `galaxy.json` and `missions.json`, plus any other data files the GM added. It never contains code.

The ruleset can change while a galaxy runs: a GM editing planets in the admin panel publishes a new version named after the original, such as `0.1.0-gm.3`. Read the manifest every time the player joins rather than assuming the version is fixed.

### 3. Identity

A player's identity is a key pair the launcher generates once:

```gdscript
var key := Crypto.new().generate_rsa(2048)
key.save("user://identity.key")
```

The server accepts RSA keys of at least 2048 bits (what Godot's built-in `Crypto` class supports) and Ed25519 keys, sent as a PEM `PUBLIC KEY` block. `key.save_to_string(true)` produces one.

The player's fingerprint, their ID on every galaxy, is the lowercase hex SHA-256 of the public key's DER bytes (the base64 body of the PEM block). The challenge response includes it too.

### 4. Login

1. `POST /api/v1/auth/challenge` with `{"public_key": "<PEM>"}` returns a `nonce`. It is valid for 60 seconds and works for one attempt only.
2. Build the login message: these four lines joined with `\n`, with no trailing newline:

   ```
   LibreTroopers login v1
   server_key: <server_key from the manifest>
   nonce: <nonce>
   timestamp: <Unix time in seconds>
   ```

   The timestamp must be within 5 minutes of the server's clock.
3. Sign the message's UTF-8 bytes. RSA signs the SHA-256 of the message with PKCS #1 v1.5:

   ```gdscript
   var ctx := HashingContext.new()
   ctx.start(HashingContext.HASH_SHA256)
   ctx.update(message.to_utf8_buffer())
   var signature := Crypto.new().sign(HashingContext.HASH_SHA256, ctx.finish(), key)
   ```

   Ed25519 signs the message bytes themselves.
4. `POST /api/v1/auth/verify` with `{"nonce", "timestamp", "signature"}` (signature in standard base64, as `Marshalls.raw_to_base64` produces). The answer has a `token`, its `expires_at` and the player's profile.

Including the server key in the message means a signature made for one galaxy is useless on any other.

### 5. Registration

If verify answers `404 not_registered`, `details.registration` says how this galaxy accepts players. Ask for a name (2 to 32 characters) and, in `invite` mode, an invite code. Then request a **new** challenge, sign it the same way, and `POST /api/v1/auth/register` with the signed fields plus `name` and `invite_code`.

| Mode | Result |
| --- | --- |
| `open` | `200` with a session |
| `invite` | `200` with a session if the code is valid |
| `approval` | `202 pending_approval`: log in again once a GM has approved the account |
| `oidc` | `501 not_implemented` for now |

New accounts start on probation (`probation: true` in the profile).

### 6. Using the session

Send `Authorization: Bearer <token>` on authenticated requests. Sessions last 24 hours; when a request answers `401 unauthorized`, log in again. `POST /api/v1/auth/logout` ends the session.

| Endpoint | Auth | Returns |
| --- | --- | --- |
| `GET /api/v1/me` | Session | Profile: name, role, trust level, probation, XP, level, currency, unlocks |
| `GET /api/v1/war` | None | Tick, factions with colours, sectors, planets (owner, liberation, position, mission types), supply lines, defense events, major orders |
| `GET /api/v1/war/history?planet=<id>&from=&to=` | None | A planet's liberation over time (RFC 3339 times; default the last 7 days) |

The war changes once per tick (`tick_minutes` in the war state, 5 by default), so polling `/api/v1/war` more often gains nothing. Live updates over a WebSocket come later.

### 7. Launching the game

The design has the launcher start the game with the galaxy URL and the session token, for example `OS.create_process(game_path, ["--galaxy", url, "--token", token])`. Other users on the same machine can see command-line arguments, so a later version may hand the token over differently.

## Errors

Every error is JSON: `{"error": "<code>", "message": "<for people>", "details": {...}}`. Branch on `error`, not on `message`.

| Code | Status | Meaning and what to do |
| --- | --- | --- |
| `invalid_request` | 400 | Malformed request. A launcher bug. |
| `invalid_key` | 400 | The public key isn't a usable RSA (2048+ bits) or Ed25519 key. |
| `invalid_name` | 400 | The name isn't 2 to 32 characters. |
| `challenge_expired` | 401 | The nonce is unknown, used or older than 60 seconds. Request a new challenge. |
| `invalid_timestamp` | 401 | The computer's clock is more than 5 minutes off. Tell the player. |
| `invalid_signature` | 401 | The signature doesn't match. A launcher bug, or the wrong `server_key`. |
| `unauthorized` | 401 | The session is missing or expired. Log in again. |
| `banned` | 403 | `details.source` is `local` or the ban list's URL (where to appeal); `details.expires_at` if temporary. |
| `pending_approval` | 403 | A GM hasn't approved the account yet. |
| `invite_required`, `invite_invalid` | 403 | Ask for an invite code, or a different one. |
| `registration_closed` | 403 | The galaxy isn't accepting new players. |
| `not_registered` | 404 | Register first; `details.registration` is the mode. |
| `not_found` | 404 | Unknown planet or ruleset version. |
| `already_registered` | 409 | Log in instead. |
| `rate_limited` | 429 | Wait for the `Retry-After` header's seconds. |
| `not_implemented` | 501 | OpenID Connect registration isn't available yet. |
| `busy` | 503 | Too many logins in progress; retry shortly. |

## Not built yet

- WebSocket live updates (`/api/v1/ws`), lobbies, mission tickets: the client's side of the protocol.
- OpenID Connect registration.
- Mods (`required_mods` is always empty).
