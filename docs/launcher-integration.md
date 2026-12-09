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
| Approval mode | `libretroopers-server player list -pending`, then `player approve <id or fingerprint>` |
| A GM account | `libretroopers-server gm add <fingerprint>` |
| A lost key | `libretroopers-server player replace-key <player> <new fingerprint>` |
| Browser sign-in | Turn on passkeys or add a provider on the admin panel's Sign-in page |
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
   │  or: browser /login → loopback → POST /api/v1/auth/token
   │  GET /api/v1/me, GET /api/v1/war         │
   │─────────────────────────────────────────▶│  Authorization: Bearer <token>
```

### 1. Manifest

`GET /.well-known/libretroopers.json` returns the galaxy's name, registration mode, `server_key`, ruleset version, hash and download path, and `required_mods` (always empty for now).

Store `server_key` the first time the player joins a galaxy. If a later manifest shows a different key, warn the player before continuing: either the GM lost their key or someone is impersonating the galaxy.

### 2. Ruleset

Cache rulesets by their `sha256`. If the manifest's hash isn't cached, download `ruleset.url` (a path relative to the galaxy's URL) and compare the SHA-256 of the downloaded bytes with the manifest's. Godot's `ZIPReader` can read the archive.

The archive holds `ruleset.json`, `factions.json`, `galaxy.json` and `missions.json`, plus any other data files and images (PNG, JPEG, WebP) the GM added. It never contains code. `galaxy.json`'s optional `map` section and the `color`, `label_position`, `border`, `size` and `hidden` fields describe how the map looks; `GET /api/v1/war/map` gives the same with defaults filled in and each sector's territory worked out, which is simpler to draw from.

The ruleset can change while a galaxy runs: a GM editing planets in the admin panel publishes a new version named after the original, such as `0.1.0-gm.3`. Read the manifest every time the player joins rather than assuming the version is fixed.

### 3. Identity

A player's identity is a key pair the launcher generates once:

```gdscript
var key := Crypto.new().generate_rsa(2048)
key.save("user://identity.key")
```

The server accepts RSA keys of at least 2048 bits (what Godot's built-in `Crypto` class supports) and Ed25519 keys, sent as a PEM `PUBLIC KEY` block. `key.save_to_string(true)` produces one.

The key's fingerprint is the lowercase hex SHA-256 of the public key's DER bytes (the base64 body of the PEM block). The challenge response includes it too. The fingerprint names the key, not the player: an account can have several keys, and keeps its own ID (`id` in the profile) when its keys change.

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
| `oidc` | `403 provider_required`: the player signs up through the browser (step 6) |

New accounts start on probation (`probation: true` in the profile).

### 6. Signing in through the browser

A galaxy can also let players sign in with a passkey or a sign-in provider such as Discord or GitHub, which the GM sets up. The manifest lists them in `auth.passkeys` and `auth.providers`. These sign-ins happen in the browser, so the launcher hands off to it the way desktop apps sign in with OAuth:

1. Make a random `code_verifier` (43 to 128 characters of `A-Z a-z 0-9 - . _ ~`) and its `code_challenge`: the SHA-256 of the verifier in base64url without padding. Make a random `state` too.
2. Listen on a port on `127.0.0.1` and open the browser at `<galaxy URL><auth.browser_login>?redirect_uri=http://127.0.0.1:<port>/callback&code_challenge=<challenge>&state=<state>`.
3. The player signs in (or signs up) and agrees to sign in the launcher. The browser then requests `redirect_uri?code=<code>&state=<state>`. Check that `state` matches, and answer with a page telling the player to go back to the launcher.
4. `POST /api/v1/auth/token` with `{"code", "code_verifier"}` within 2 minutes. The answer is a session, as from verify.
5. Offer to add the launcher's key to the account (step 7), so later logins need no browser.

The redirect only goes to a loopback address, and the code is useless without the verifier, so another program that sees the redirect can't use it. `sign_in_with_browser()` in the GDScript client does all of this.

### 7. Keys on more than one computer

A signed-in launcher can add its key to the account: get a challenge for the key, sign the login message as for a login, and `POST /api/v1/me/keys` with the signed fields. With `"replace": true` the account's other keys are removed and its other sessions end, for a player whose old key was lost or stolen. A key that belongs to another account answers `409 key_in_use`.

Players can also manage keys, passkeys and linked accounts on the galaxy's `/account` page, and delete their account there. A GM can replace a player's key from the admin panel when the player can't sign in at all.

### 8. Using the session

Send `Authorization: Bearer <token>` on authenticated requests. Sessions last 24 hours; when a request answers `401 unauthorized`, log in again. `POST /api/v1/auth/logout` ends the session.

| Endpoint | Auth | Returns |
| --- | --- | --- |
| `GET /api/v1/me` | Session | Profile: name, roles (with colors and end dates), permissions, whether the admin panel is open to them, their clan and rank, trust level, probation, XP, level, currency, unlocks. `role` is `gm` for an Administrator, kept for older launchers. |
| `GET /api/v1/war` | None | Status (`preparing`, `running` or `ended`, with the outcome), turn (`tick`), when the next is due, enlisted players, factions with colors and descriptions, sectors, biome and mission type names, planets (owner, liberation, position, mission types, whether players can attack them), supply lines, defense events, major orders, the latest war events |
| `GET /api/v1/war/history?planet=<id>&from=&to=` | None | A planet's liberation over time (RFC 3339 times; default the last 7 days) |
| `GET /api/v1/war/map` | None | How to draw the map: bounds, background, grid, planet scale, default layers, starting view, the style, and each sector's territory as polygons with its color, label spot and borders. Each cell names its planet (`cell_planets`); `outline` is the territory with rounded corners and a gap from its neighbors, and `areas` splits it between the sector's planets. `planet_edges` are where two planets' cells meet, so a front line is the edges between planets different factions hold. Changes only with `ruleset_version`; it sends an `ETag`. |
| `GET /api/v1/war/map/background` | None | The background image, if the map has one |
| `GET /api/v1/clans` | None | Every clan: name, tag, member count, join mode and logo |
| `GET /api/v1/clans/<id>` | None (a session adds what the player can do there) | A clan, its ranks and members, with members' public role badges |
| `POST /api/v1/clans/join` | Session | Join a clan with an invite code (`{"code": "C-..."}`) |
| `GET /api/v1/posts?limit=&offset=` | None | The galaxy's news, pinned posts first, then newest first, with the total count. Bodies are Markdown. Scheduled posts appear once their time comes, so ask again rather than caching. |
| `GET /api/v1/posts/<id>` | None | One published post |
| `GET /api/v1/site` | None | The website's look as GMs set it: title, logo, colors (dark and light), fonts, and the names it uses for planets, sectors, players and so on. Use the names and colors to match the galaxy's website. |

The war changes once per turn (`turn_hours` in the war state, 12 by default; `next_tick_at` says when the next is due while the war runs), so polling `/api/v1/war` more often gains nothing: refresh at `next_tick_at`, or every few minutes when it is absent. Live updates over a WebSocket come later.

### 9. Launching the game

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
| `provider_required` | 403 | The galaxy only takes new players through a sign-in provider. Sign up through the browser. |
| `invalid_code` | 400 | The browser sign-in code is unknown, used, expired, or doesn't match the verifier. Sign in again. |
| `not_registered` | 404 | Register first; `details.registration` is the mode. |
| `not_found` | 404 | Unknown planet or ruleset version. |
| `already_registered` | 409 | Log in instead. |
| `key_in_use` | 409 | The key belongs to another account. |
| `rate_limited` | 429 | Wait for the `Retry-After` header's seconds. |
| `busy` | 503 | Too many logins in progress; retry shortly. |

## Not built yet

- WebSocket live updates (`/api/v1/ws`), lobbies, mission tickets: the client's side of the protocol.
- Mods (`required_mods` is always empty).
