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
