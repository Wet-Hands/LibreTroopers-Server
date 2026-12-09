# LibreTroopers-Server

Free and Open Source server for the LibreTroopers ecosystem. This is what the client connects to for information on a space-war.

A GM runs one `libretroopers-server` binary to host a galaxy. It owns the war, the players, matchmaking and the web UI (a public war map plus a GM admin panel). It never carries mission gameplay traffic: squads connect to each other directly, and the server only matches them, relays connection setup and checks the results they report.

> **Status:** early. A launcher can join a galaxy: read its manifest, download and verify its ruleset, register and log in with a key pair, and read the player's profile and the war map. GMs run the galaxy from the admin panel. The war simulation, WebSocket, lobbies and missions are still to be built. See [docs/launcher-integration.md](docs/launcher-integration.md).

## Quick start

Requirements: Go 1.26+, Node 22.17+.

```bash
cp config.example.toml config.toml   # optional: without it, defaults are used
make run
```

Then open http://localhost:8080: the war map is public, so anyone can follow the war without an account. On first start the server generates `data/server_key.pem` and creates the galaxy from the example ruleset in `rulesets/example`. **Back up the key**: if it is lost, every player sees a changed-key warning.

Make yourself the first GM, with the Gamemaster role (your key fingerprint comes from the launcher):

```bash
./bin/libretroopers-server gm add <fingerprint>
```

## Admin panel

GMs run the galaxy at `<public_url>/admin`. Each person sees only the pages their [roles](#roles-and-permissions) allow:

- **Players:** approve or reject new accounts, give and take roles (with an end date for a term), add a Gamemaster by fingerprint before their first login, ban and unban, replace the key of a player who lost theirs, delete accounts.
- **Roles:** create, rank and change roles and their permissions. See [Roles and permissions](#roles-and-permissions).
- **Invites:** create and revoke invite codes.
- **Galaxy:** add, edit and remove planets on a map, with their sector, biome, position, starting owner and liberation, resistance, missions, supply lines, size on the map, and whether they're hidden from players; add, rename and remove sectors and biomes; add, rename, recolor and remove factions (and set enemies' aggression); set a planet's current owner and liberation in the war.
- **Map:** see [The galaxy map](#the-galaxy-map).
- **Posts:** write news for players. See [News posts](#news-posts).
- **Settings:** galaxy name, registration mode, registration rate limit, login length, turn length, war speed and expected players. A setting changed here takes effect at once and wins over the config file until it is reset. The website's look is set here too: see [The website's look](#the-websites-look).
- **Sign-in:** let players sign in on the website with passkeys, or with sign-in providers (OpenID Connect or OAuth2: presets for Discord, GitHub, Google and GitLab, or any other provider). See [Signing in](#signing-in).
- **War:** start, pause, step and end the war, start and manage enemy attacks, and set the war's rules. See [The war](#the-war).
- **AI assistants:** GMs with *Manage AI assistants* see and revoke the AI assistants players have connected. See [AI assistants](#ai-assistants).
- **Audit log:** everything GMs, the command line and the server changed.

Log in with a passkey or provider you set up, or with your launcher's key file (`identity.key`). The browser signs the login itself; the key is never uploaded. You need a secure connection (HTTPS, or `localhost`).

If you run the server, you can also log in without a key file:

```bash
./bin/libretroopers-server admin link
```

It prints a link that logs you in as the server console for an hour (`-hours` changes that). Anyone with the link can use it until then, so treat it like a password.

**How galaxy edits work.** The configured ruleset folder is never changed. The first edit copies it to `<data_dir>/ruleset`, and every edit saves a new version there, named after the original (`0.1.0-gm.1`, `0.1.0-gm.2`, ...). Launchers download the new version the next time they join. A planet removed in the panel is retired like one removed from a ruleset: players stop seeing it and its war history is kept. **Reset to configured ruleset** throws the edited copy away. If you change the configured ruleset while an edited copy exists, the galaxy keeps playing the edited copy, and the panel tells you so; reset to switch.

## Signing in

Every player has a key the launcher made for them. A galaxy can also offer, on its website:

- **Passkeys**, turned on in the admin panel's Sign-in page (or `auth.passkeys = true`). They're tied to the domain in `galaxy.public_url`, which must be HTTPS (or `localhost`), not an IP address. If the galaxy moves to another domain, existing passkeys stop working.
- **Sign-in providers**, added on the same page. Register the galaxy with the provider as a web app, give it the redirect URI the page shows (`<public_url>/api/v1/auth/oidc/callback`), and paste its client ID and secret. OpenID Connect providers only need their issuer URL; for plain OAuth2 ones (Discord, GitHub) you give the authorize, token and user info URLs and which user info field is the account ID.

Players sign in at `<public_url>/login`, and manage their keys, passkeys and linked accounts, or delete their account, at `<public_url>/account`. The launcher can sign in through the same page ([how](docs/launcher-integration.md#6-signing-in-through-the-browser)). Set the registration mode to `oidc` to make new players sign up with a provider.

## Commands

| Command | What it does |
| --- | --- |
| `serve` | Run the server |
| `migrate` | Bring the database schema up to date and exit (`serve` does this too) |
| `backup [-o dir]` | Write a consistent database snapshot, the server key, the edited ruleset, uploaded images and fonts, and the config to `dir` (default `<data_dir>/backups/<time>`) |
| `healthcheck [-url u]` | Exit 0 if the running server answers `/healthz` (for container health checks) |
| `ruleset check [folder]` | Validate a ruleset and print its hash (default: the one the galaxy plays) |
| `admin link [-hours n] [-player id]` | Print a link that logs in to the admin panel, as the server console or as a GM |
| `gm add <fingerprint>` | Give a key's owner the Gamemaster role, or make a Gamemaster account for the key. The first GM is made this way (or with `admin link`) |
| `player list [-pending]` | List players |
| `player approve <player>` | Approve an account (registration mode `approval`) |
| `player replace-key <player> <fingerprint>` | Give a player who lost their key a new one: their keys are removed and their sessions end |
| `player delete [-yes] <player>` | Delete an account and its progress |
| `invite create [-uses n] [-expires d]` | Create an invite code (registration mode `invite`) |
| `planet set <id> [-owner f] [-liberation n]` | Set a planet's owner or liberation |
| `simulate <planet> [-missions n] [-type t] [-difficulty n] [-objectives 0-1]` | Queue made-up mission results for the next turn, to test and tune the war before the game plays missions. Prints what the next turn will make of them |
| `version` | Print the version |

`<player>` is an account ID or a key fingerprint, as `player list` shows them. Commands take `-config <file>` (default `config.toml`) before their other arguments. The player, invite and planet commands do the same as the admin panel, and each writes to the audit log.

## The war

The war moves in turns, every *Hours per turn* (12 by default, in Settings or `war.turn_hours`; decimals work, such as 0.5 for half an hour). The 5-minute `war.tick_minutes` of earlier versions is gone: a config file that still sets it gets a warning and 12-hour turns, and a turn length set in the admin panel carries over in hours. A new galaxy is **preparing**: nothing moves until a GM starts the war from the admin panel's War page. Upgrading a galaxy from before turns existed leaves it preparing too.

Each turn, in one transaction:

1. **Liberation.** Mission results queued since the last turn raise the liberation of the planets they were played on: `speed ÷ max(active players, expected players) × Σ contributions`. A mission's contribution is its type's base contribution × the difficulty's multiplier × the share of objectives completed. Active players are those with a result in the last day. Resistance lowers liberation by its rate per hour.
2. **Capture.** An enemy planet at 100% goes to the players.
3. **Attacks.** Results on a planet under attack add to its defense the same way. Reaching the defense needed holds the planet; at the deadline the attacker takes it.
4. **Enemy attacks** start, if their rules allow (below).
5. **The end:** the war ends if an end condition is met.
6. **History** for the charts, and the events in the website's *Latest* list, are written.

If the server was down, the missed turns are skipped: it plays one, and the next comes a full turn later. While the war is paused, no turns run and attack deadlines stand still. **Play a turn now** plays one at once, also while paused, so a GM can step through turns.

The War page's tabs set the rules. Changes count from the next turn, and every change is in the audit log.

- **Front line:** whether players can attack only enemy planets with a supply line to a planet they hold (the default), or any enemy planet. Resistance only lowers planets players can attack, and missions elsewhere have no effect.
- **Enemy attacks**, for each enemy faction:
  - **Attacks on its own:** off by default. GMs can start attacks for any enemy by hand either way.
  - **When:** how many a day on average (by default 2 × its aggression), how many at once, the least time between two, and how long after the war starts the first can come. A long turn can start several at once, up to how many may run at once, unless they must be spaced out.
  - **Where:** planets next to its own or any player planet, picked at random, the one the players took most recently (a counterattack), or the one with the most supply lines to its planets. Some planets can be kept out of its reach.
  - **Each attack:** hours to defend (48 by default: attacks are settled at the end of a turn, so keep this a few turns long), the defense needed, defense lost per hour, and the planet's liberation once the enemy takes it. An attack keeps the numbers it started with.
- **Ending:** none by default, so the war goes on until a GM ends it. Victory when the players hold every planet or a chosen set. Defeat when they hold none, or when an enemy takes any of a chosen set (such as a home world). Or the war ends after a number of turns or at a date.

A GM can also end the war with victory, defeat or neither, and then prepare a new one, optionally putting every planet back to its starting owner and liberation. Turn numbers carry on from war to war.

Until the game can play missions, a GM can run the war by hand: move planets on the Galaxy page, and start, extend or call off attacks on the War page. Owner changes show in the *Latest* list as captures and losses. Or try the pace with `simulate`, which queues made-up results through the same code real missions will use:

```bash
./bin/libretroopers-server simulate kiln -missions 20 -difficulty 3
```

## The website's look

The admin panel's Settings page also sets how the galaxy's website looks. Every change applies at once, and each setting, or a whole group, can be put back to its default.

- **Identity:** the website's title, a logo, the browser tab icon, footer links, and the text and image shown when the address is shared in Discord or on social media. The server puts these in each page's HTML, so link previews work without JavaScript.
- **Colors:** a dark or light scheme, or each visitor's device setting, and all ten colors of each scheme. A preview shows the colors before you save them, with a warning for any text that would be hard to read.
- **Fonts:** for text, headings and codes, from 13 bundled fonts (under the SIL Open Font License, served by this server, so visitors' browsers contact nobody else), the system's fonts, or an uploaded WOFF2 file; the text size; and whether sector names are in capitals.
- **Names:** what the website calls planets, sectors, factions, players, turns, supply lines, objectives and missions (singular and plural), and words such as "controlled" and "under attack". The defaults avoid names tied to any one game.
- **Home page:** which sections show and in what order, whether the number of players shows, the join box's text, the navigation links' names, and the date and number format and clock.
- **Advanced:** custom CSS. It stays out of the admin panel unless you allow it, so a mistake in it can't lock GMs out.

Uploaded images and fonts are kept in `<data_dir>/site-assets` (included in backups). Launchers can read the names and colors from `GET /api/v1/site`.

## The galaxy map

The war map shows each sector as a territory: the area nearer to its planets than to any other planet, out to a set distance from them. The server works territories out whenever the ruleset changes, so the website and launchers draw the same map. In the admin panel's Galaxy page, GMs can change:

- **Map tab:** the style the map draws sectors in: **classic** (tinted cells with thin borders), **atlas** (each world's ground in its holder's color, a band in the sector holder's color, and the players' front line), **tactical** (glowing outlines on a dark grid, with worlds held against their sector hatched) or **nebula** (soft clouds of light around each world); how much sector corners are rounded and the gap between sectors, which each style sets unless the GM does; background color and image (PNG, JPEG or WebP, saved in the ruleset), colors of supply lines, borders, sector names, liberation rings, attacks and the selected planet, how strongly sectors are tinted, the map's area, a grid, planet size, how far territories reach, which layers show when the map opens (sectors, sector names, supply lines, planet names, liberation, grid), where it starts and how far it zooms.
- **Sectors tab:** where a sector's name goes, and a hand-drawn border in place of the worked-out territory. A sector takes the color of the faction holding most of its planets, and is gray while two or more factions hold the same number.
- **Biomes tab:** a color, drawn as the outline of the biome's planets.
- **Planets:** a planet's size, and hiding it: hidden planets stay in the war but are left off the public map and war state.

All of it is stored in the ruleset's `galaxy.json` (a `map` section, and fields on sectors, biomes and planets), so it can be written there by hand too. Visitors zoom with the buttons, Ctrl + scroll or a pinch, drag to move around, and turn layers on and off under the map.

## Roles and permissions

What a player may do comes from their roles, which work like Discord's. A role has a name, a color, a rank and permissions; a player can hold several and has the permissions of all of them.

- **Everyone** is built in: every player has it. It starts with **Found a clan**, and lets assistants read the war map and the player's account.
- **Gamemaster** is built in and always has **Administrator**, which allows everything but the AI permissions. Upgrading a galaxy gives every existing GM this role.
- **Other permissions** each open a part of the admin panel: change settings, change sign-in, edit the galaxy, run the war, view the audit log, approve players, manage invites, ban players, manage accounts, manage roles, write posts (drafts only), publish posts, moderate clans, and manage AI assistants.
- **AI permissions** say what holders' AI assistants may read or write, by area. See [AI assistants](#ai-assistants).
- **Ranks:** without Administrator, someone can only change roles ranked below their own highest role, give them to players ranked below them, grant permissions they have, and ban or change the accounts of players ranked below them. Nobody can ban an Administrator.
- **Terms:** a role can be given until a date, such as an elected official's term, and ends on its own. Roles with Administrator can't have an end date.
- **Badges:** a public role shows as a badge next to its holders' names, such as in clan member lists. Hidden roles don't.
- **Safety:** the galaxy always keeps at least one Administrator, and nobody can take Administrator away from themselves. The server console (`admin link`) and the command line can always do everything (but connect an AI assistant), so a galaxy can't be locked out.

Every role change goes in the audit log.

## Clans

Players can found a clan (if their roles have **Found a clan**) and lead it. A clan belongs to the player faction and has a name, a tag shown as `[TAG]`, a description and a logo (PNG, JPEG or WebP, up to 256 KiB). Each player is in at most one clan; how many members a clan can have is set in Settings → Clans.

- **Joining:** a clan is open (players join at once), takes requests (its recruiters accept or turn them down), or is invite only. Invite codes, which recruiters make, work whatever the join mode.
- **Ranks:** every clan has a Leader rank, held by one member, and a Member rank for new members; leaders add ranks in between, such as Officer. Rank permissions are Edit the clan, Recruit, Remove members and Manage ranks, and like galaxy roles they only reach members and ranks below one's own.
- **Leaders** hand the clan over to another member, or disband it. If a leader leaves or their account is deleted, the highest-ranked member leads; a clan left empty is deleted.
- **Moderators** (the **Moderate clans** permission) can rename a clan, remove its logo or members, and disband it. These go in the audit log.

The website has a Clans page (`/clans`), and the player's profile (`GET /api/v1/me`) includes their clan for launchers.

## News posts

GMs write news in the admin panel's **Posts** page, in Markdown, with a preview. A post can be:

- a **draft**, which only GMs see;
- **published** now;
- **scheduled** for a date and time (in the GM's time zone), after which it shows on its own. The server checks the time whenever posts are read, so a post appears on time even if the server was down at that moment. A scheduled post can be sent out early, moved back to drafts, or rescheduled;
- **archived**, which hides it and keeps it. Deleting removes it for good.

A pinned post stays at the top. Published posts show on the website's News page (`/news`), in a News box on the home page (the `news` section in Settings → Home page), and to launchers through `GET /api/v1/posts`. Raw HTML in a post is shown as text, never run. Every change goes in the audit log.

## AI assistants

Any player can connect their own AI assistant to the galaxy and ask it about the war: which sectors are slipping, how a planet's liberation moved this week, and for a GM, what other GMs changed. The server speaks the [Model Context Protocol](https://modelcontextprotocol.io) at `<public_url>/mcp` (Streamable HTTP). The assistant brings its own model and subscription, so the server needs no AI account or key of its own.

For now an assistant can only **read**. Its tools are:

| Tool | Area | What it returns |
| --- | --- | --- |
| `galaxy_overview` | War map | War status, the ruleset, factions and the planets they hold, sectors and who controls them, biomes, mission types, active defense events and major orders, player counts |
| `list_planets` | War map | Every planet's owner, liberation, resistance, supply-line neighbors and whether it's hidden, by sector or owner |
| `planet_history` | War map | A planet's liberation and owner over the last hours, and each change of owner |
| `my_account` | Your account | The player's profile, progress, clan and roles, and what the assistant may use |
| `list_posts` | News | News posts, drafts and scheduled ones included |
| `audit_log` | Audit log | What GMs, the command line and the server changed |

Hidden planets show in the war map tools only to an assistant that may read the galaxy or the war.

Players connect one from their account, under **Sign-in & security**, in one of two ways:

- **Sign in through the assistant.** Add `<public_url>/mcp` to it as a custom connector (a remote MCP server). It sends the player to the galaxy's website to sign in and approve it, then connects, with no token to copy. In Claude Code, `claude mcp add --transport http libretroopers https://orion.example.net/mcp`, then `/mcp` to sign in.
- **A token**, for assistants that can't sign in. It's shown only once. In Claude Code:

  ```bash
  claude mcp add --transport http libretroopers https://orion.example.net/mcp --header "Authorization: Bearer <token>"
  ```

  Other MCP clients need the same address and header.

Signing in is OAuth 2.1 as the MCP authorization spec describes it. The galaxy is its own authorization server, with protected resource metadata (RFC 9728), server metadata (RFC 8414), dynamic client registration (RFC 7591) at `/oauth/register`, PKCE, and a token endpoint at `/oauth/token`; the approval page is `/oauth/authorize` on the website. It only works at `galaxy.public_url`, which assistants check, and needs https there except on localhost. An assistant's access token lasts an hour and it renews it itself; it stays connected while it's used at least every 90 days.

### What an assistant may do

What an assistant may read or write is set by area, with **AI permissions** in the role editor, separately from what the player may do themselves. An assistant can use an area only when all three allow it:

1. **A role gives the AI permission.** Administrator doesn't include AI permissions, so a GM's assistant gets nothing beyond a player's until a role says so. Everyone starts with reading the war map and the player's own account.
2. **The player has the area's own permission**, so an assistant never gets more than its owner. Reading the audit log also needs *View the audit log*, news needs *Write posts* or *Publish posts*, the galaxy needs *Edit the galaxy*, the war needs *Run the war*, and players needs one of the player-management permissions.
3. **The player allowed it when connecting.** The approval page and the token form tick reading every allowed area to start with; writing is always the player's choice. To change what a connection may use, connect it again.

| Area | Read | Write |
| --- | --- | --- |
| War map | The public war (any player) | — |
| Your account | Profile, progress, clan, roles (any player) | — |
| War | Hidden planets | Pause the war, set planets' owner and liberation |
| Galaxy | Hidden planets, the galaxy as defined | Edit planets, sectors, factions, biomes, the map |
| News | Drafts and scheduled posts | Write and edit drafts |
| News publishing | — | Publish, schedule and archive posts (needs *Publish posts*) |
| Players | The player list, approvals, bans | Approve players, make invites |
| Audit log | Everything GMs changed | — |

Writing, and reading players, have no tools yet: the role editor says so, and those boxes do nothing so far. Some things are never open to assistants, whatever the roles say: roles, sign-in settings, account keys and deletion, bans, galaxy settings, and AI access itself.

An assistant's scopes are the areas, such as `news:read` or `galaxy:write`; an assistant that signs in may ask for some, and the player chooses. An assistant stops working when it expires, when it's revoked (by its owner, or by a GM with *Manage AI assistants*, who sees everyone's under **AI assistants** in the admin panel), when its owner is banned, or when its owner's roles no longer let assistants read anything. If roles change, it keeps only what they still allow. A token works only on `/mcp`, not on the rest of the API. Connecting and revoking go in the audit log. The server console can't connect one: an assistant acts for an account.

## Rulesets

A ruleset is a folder of data files that defines the galaxy: factions, the map (biomes, sectors, planets, supply lines) and missions (difficulty levels, mission types). Its format is defined by the JSON Schemas in [`schemas/ruleset/v1`](schemas/ruleset/v1), and [`rulesets/example`](rulesets/example) is a small working one. Players download it as a zip whose SHA-256 is in the galaxy manifest.

Rulesets are data only: the server refuses any file that isn't `.json`, `.md` or `.txt`, or a `.png`, `.jpg`, `.jpeg` or `.webp` image that really is one. When a ruleset changes, existing planets keep their owner and liberation; planets that were removed are retired, with their history kept. GMs can also edit the galaxy in the [admin panel](#admin-panel).

## Configuration

One TOML file (see [`config.example.toml`](config.example.toml)). Registration defaults to `approval`. Any key can be overridden with an environment variable named `LIBRETROOPERS_<SECTION>_<KEY>`, for example `LIBRETROOPERS_WAR_TURN_HOURS=6`. Lists are comma-separated. Settings changed in the admin panel win over both; the panel shows which ones are changed and can reset them.

SQLite is the only database for now. `database.driver` exists so that others can be added later without changing the config format.

## Docker

Images for linux/amd64 and linux/arm64 are published to `ghcr.io/wet-hands/libretroopers-server` for every `v*` tag (`latest` follows the newest release). To build one yourself:

```bash
make docker
```

```bash
docker run -p 8080:8080 \
  -e LIBRETROOPERS_GALAXY_NAME="My Galaxy" \
  -v libretroopers-data:/var/lib/libretroopers/data \
  libretroopers-server
```

Settings come from `LIBRETROOPERS_*` variables, or from a `config.toml` mounted at `/var/lib/libretroopers/config.toml`. Keep `/var/lib/libretroopers/data` on a volume: it holds the database, the server key, the edited ruleset and backups. The image is distroless and runs as uid 65532. It has no shell, so run admin commands through the binary, for example `docker exec <container> libretroopers-server gm add <fingerprint>`. Docker's health check uses the `healthcheck` command.

[`deploy/`](deploy) has a Compose setup that puts the server behind Caddy for HTTPS, with backup, restore and upgrade steps. The design calls for a separate deploy repository; `deploy/` can move there once it exists.

## Layout

```
cmd/libretroopers-server/   main: commands, config, wiring, startup
api/openapi.yaml            REST contract (source of truth; Go types are generated)
schemas/ruleset/v1/         ruleset format (JSON Schema)
rulesets/example/           a small example galaxy
docs/                       launcher integration guide and example GDScript client
deploy/                     Docker Compose setup (server + Caddy)
internal/
  api/          REST handlers (implements the generated interface)
  admin/        GM actions on players, bans and invites
  roles/        roles and permissions
  clans/        clans, their ranks, members and invite codes
  news/         news posts: drafts, publishing and scheduling
  mcpserver/    the MCP endpoint (/mcp) and OAuth sign-in for players' AI assistants
  settings/     settings GMs change in the admin panel
  rulesetstore/ the ruleset copy GMs edit in the admin panel
  ws/           WebSocket hub: sessions, subscriptions, fan-out
  auth/         challenges, tokens, registration modes, OIDC
  players/      profiles, progression, probation
  war/          galaxy state, turn loop, rules, attacks, events
  ruleset/      load, validate and hash the ruleset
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
