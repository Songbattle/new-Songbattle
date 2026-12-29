# new-Songbattle


## Deployment behind Cloudflare Tunnel

`docker-compose.yml` runs the app together with `cloudflared`, which connects
out to Cloudflare. The server needs no open inbound port for the site; port 8080 is only
bound to `127.0.0.1` for local access.

1. In the [Cloudflare dashboard](https://dash.cloudflare.com), go to **Networking → Tunnels** and create a tunnel.
2. Copy only the token from the install command shown there (the long value after `--token`)
   and add it to `.env` on the server, together with the public URL:

   ```bash
   TUNNEL_TOKEN=...
   PUBLIC_URL=https://yourdomain.com
   ```

   Never commit the token: anyone who has it can run the tunnel.
3. Start everything with `docker compose up -d`. The tunnel should show as **Healthy** in the dashboard.
4. In the tunnel, under **Routes**, add a **Published application** with your hostname and the
   service URL `http://songbattle:8080` (the Compose service name, not `localhost`).
   If a DNS record for the hostname already exists, replace it with the tunnel's.

If the tunnel does not connect, check `docker compose logs cloudflared`.
For the other variables, see [AUTHENTICATION.md](AUTHENTICATION.md).

## Data

The app keeps its files next to `docker-compose.yml`:

- `./data`: Spotify token, battle counts and admin settings. Keep it private and back it up.
- `./results`: generated result images, deleted after `UPLOAD_TTL_DAYS`.

### Moving from the old Docker volumes

Earlier versions kept these files in the Docker volumes `songbattle-data` and `songbattle-results`.
Copy them out **before** the first `docker compose up -d` with the new file, while the old container
still exists. Otherwise the app starts empty and Spotify has to be connected again:

```bash
docker stop songbattle
mkdir -p data results
docker cp songbattle:/app/data/. ./data
docker cp songbattle:/app/web/results/. ./results
ls -la data   # should list spotify_token.json and stats.json
docker compose pull
docker compose up -d
```

The old volumes are not deleted. Once everything works, find them with
`docker volume ls | grep songbattle` and remove them with `docker volume rm`.

## Server-specific settings and updates

Put settings for one server, such as labels, in `docker-compose.override.yml` next to
`docker-compose.yml`. Compose merges both files on its own, and git ignores the override, so
`git pull` never conflicts with it:

```bash
cp docker-compose.override.example.yml docker-compose.override.yml
docker compose config   # shows the merged result, including the secrets from .env
docker compose up -d
```

Every push to `main` builds the image `ghcr.io/songbattle/new-songbattle:latest`. To update by hand:

```bash
git pull
docker compose pull
docker compose up -d
```

The label in the example lets [Watchtower](https://github.com/nicholas-fedor/watchtower) do this for
the image. It only replaces the image: when a release changes `docker-compose.yml`, for example to
pass on a new variable, run the commands above once.

Watchtower can only update an image that was pulled. After a local `docker compose build`, run
`docker compose pull` and `docker compose up -d` to go back to the published one.

## Imprint (Impressum)

The page `/imprint` and its link in the footer appear once the operator's details are set in
`.env` on the server. They are public on the site but never belong in the repository:

```bash
IMPRINT_NAME="Erika Mustermann"
IMPRINT_STREET="Musterstraße 1"
IMPRINT_CITY="12345 Musterstadt"
IMPRINT_EMAIL="mail@example.com"
# Optional
IMPRINT_COUNTRY="Germany"
IMPRINT_PHONE="+49 123 456789"
IMPRINT_VAT_ID="DE123456789"
```

Apply changes with `docker compose up -d`. If one of the first four is missing, the page stays off and
`docker compose logs songbattle` names the missing variable.

To make harvesting harder, the details are not in the page's HTML and the page is marked `noindex`.

### Bot check (optional)

With [Cloudflare Turnstile](https://developers.cloudflare.com/turnstile/) the server only hands out the
details after a check in the visitor's browser, which usually needs no click:

1. In the Cloudflare dashboard, open **Turnstile** and add a widget in **Managed** mode with the site's hostname.
2. Add both keys to `.env` and run `docker compose up -d`:

   ```bash
   TURNSTILE_SITE_KEY=...
   TURNSTILE_SECRET_KEY=...
   ```

The check also needs `PUBLIC_URL`: the server only accepts checks done on that hostname. If one of the
three is missing, the page stays off. Without keys there is no check. Don't put further hurdles
in front of the page: an Impressum has to be easy to reach.
