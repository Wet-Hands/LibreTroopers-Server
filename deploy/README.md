# Running a galaxy with Docker Compose

This folder runs the war server behind [Caddy](https://caddyserver.com), which gets and renews the HTTPS certificate on its own.

You need:

- A machine with Docker and the Compose plugin.
- A DNS name pointing at that machine.
- Ports 80 and 443 open to the internet. Caddy needs port 80 for the certificate challenge.

The commands below use Compose v2 (`docker compose`). The old Python `docker-compose` 1.29 also works on amd64 machines:
- Write `docker-compose` wherever this page says `docker compose`.
- v1 has no `cp` command. Use `docker cp libretroopers_server_1:<path> <dest>` instead.
- v1 is no longer maintained, so move to v2 when you can.

TURN (coturn) is not part of this setup yet, because the server doesn't hand out TURN credentials yet.

## First start

```bash
cp .env.example .env
```

Edit `.env` and set at least `GALAXY_DOMAIN` and `GALAXY_NAME`. Then start everything:

```bash
docker compose up -d
```

To build the image from this checkout instead of pulling it from GHCR:

```bash
docker compose -f compose.yaml -f compose.build.yaml up -d --build
```

Caddy waits until the server reports healthy, then fetches a certificate. To check on it:

```bash
docker compose ps
```

```bash
docker compose logs -f
```

Make yourself the first GM. Your key fingerprint comes from the launcher.

```bash
docker compose exec server libretroopers-server gm add <fingerprint>
```

Then open `https://<GALAXY_DOMAIN>/admin` and log in with your launcher's key file (`identity.key`). The key is used in the browser and never uploaded. Approving players, invites, planets, settings and bans are all there.

You can also log in without the key file. This prints a link that works for an hour:

```bash
docker compose exec server libretroopers-server admin link
```

Anyone with the link can use the panel until it expires, so don't paste it anywhere public.

The command-line tools still work the same way (`player list -pending`, `player approve`, `invite create`, `planet set`, `ruleset check`). They read the same environment and data volume as the running server.

## Settings

The usual settings are in `.env`. Any other key in [`config.example.toml`](../config.example.toml) can be set in `compose.yaml` as `LIBRETROOPERS_<SECTION>_<KEY>`.

Some settings can also be changed in the admin panel's Settings page: the galaxy name, registration mode, rate limits, login length and war pacing. A value set there wins over `.env` and the config file until a GM resets it, so if a change to `.env` seems to do nothing, check that page.

Passkeys and sign-in providers (the admin panel's Sign-in page) work with the HTTPS domain Caddy serves. Register `https://<GALAXY_DOMAIN>/api/v1/auth/oidc/callback` as the redirect URI with each provider. Passkeys are tied to the domain, so changing `GALAXY_DOMAIN` later makes players add them again.

You can use a whole config file instead. Uncomment the `config.toml` mount in `compose.yaml`. The environment variables still apply on top of the file.

Two settings are already set for running behind Caddy. Leave them alone:

- `galaxy.public_url` is `https://` plus `GALAXY_DOMAIN`. Launchers see it in the manifest.
- `server.trust_proxy` is on, so rate limits and bans use the player's address rather than Caddy's. Only turn it on when a proxy you control is the only way in. Otherwise a client can choose its own address.

## Your own ruleset

1. Put the ruleset folder next to `compose.yaml` as `ruleset/`.
2. Uncomment its mount in `compose.yaml`.
3. Set `RULESET_PATH=rulesets/custom` in `.env`.
4. Check it:
   ```bash
   docker compose run --rm server ruleset check
   ```
5. Apply it:
   ```bash
   docker compose up -d
   ```

GMs can also edit planets, sectors and biomes in the admin panel without touching these files. The panel saves its edits as a copy in the data volume, and the galaxy keeps playing that copy until a GM presses **Reset to configured ruleset**.

The ruleset is loaded at startup. After editing it, restart the server to pick up the change:

```bash
docker compose restart server
```

The container runs as uid 65532, so mounted files must be readable by that user. World-readable is enough.

## Backups

The `data` volume (`libretroopers_data`) holds the database, the server key and the ruleset edited in the admin panel.

> **Don't lose the server key.** The launcher pins it, so a galaxy with a new key looks like a different server to every player.

To back up while the server is running:

```bash
docker compose exec server libretroopers-server backup
```

The backup is written to `data/backups/<time>` inside the volume. That doesn't help if the volume itself is lost, so copy it off the volume:

```bash
docker compose cp server:/var/lib/libretroopers/data/backups ./backups
```

To restore a backup:

1. Stop the server:
   ```bash
   docker compose stop server
   ```
2. Copy the files into the volume. The image has no shell, so a throwaway container does the copying and gives the files back to uid 65532:
   ```bash
   docker run --rm -v libretroopers_data:/data -v "$PWD/backups/<time>:/backup:ro" busybox \
     sh -c 'rm -f /data/galaxy.db-wal /data/galaxy.db-shm && rm -rf /data/ruleset &&
            cp /backup/galaxy.db /backup/server_key.pem /data/ &&
            if [ -d /backup/ruleset ]; then cp -r /backup/ruleset /data/; fi &&
            chown -R 65532:65532 /data &&
            chmod 600 /data/galaxy.db /data/server_key.pem'
   ```
3. Start it again:
   ```bash
   docker compose start server
   ```

## Upgrades

To upgrade, pull the new image and restart:

```bash
docker compose pull
```

```bash
docker compose up -d
```

The server migrates the database when it starts. Take a backup first. To stay on a known version, pin it with `LIBRETROOPERS_IMAGE` in `.env`, for example `ghcr.io/wet-hands/libretroopers-server:0.2.0`.

## Without Caddy

If you already run a reverse proxy, drop the `caddy` service. Point your proxy at the server's port: by default it listens only on `127.0.0.1:8080` on the host.

Your proxy must set `X-Forwarded-For` by appending the client address. The server trusts only the last entry in that header.

If nothing sits in front of the server, set `LIBRETROOPERS_SERVER_TRUST_PROXY` to `"false"` and publish the port directly.
