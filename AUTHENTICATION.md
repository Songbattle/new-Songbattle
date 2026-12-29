# Songbattle - Centralized Authentication

## Overview

The system has been updated to use centralized server-side authentication. The Spotify token is now stored on the server and automatically used for all users.

## Changes

### Backend (Go)

1. **Global Token**: The Spotify Access Token is now stored globally on the server
2. **Auto-Refresh**: The token is automatically renewed before it expires
3. **Discord Webhook**: A notification is sent to Discord when the token expires
4. **New Endpoints**:
   - `GET /login` - Initiates Spotify OAuth for server-side authentication
   - `GET /admin-callback` - Callback handler for server token
   - `GET /api/token-status` - Returns the current token status

### Frontend (React)

1. **Login Button Removed**: No more individual user authentication
2. **Token Status**: The UI shows "No function available" when no valid token is present
3. **Disabled Search**: Search buttons are disabled when no token is available

## Setup

### 1. Environment Variables

Add the following variables to your `.env` file:

```bash
# Existing variables
SPOTIFY_CLIENT_ID=your_client_id
SPOTIFY_CLIENT_SECRET=your_client_secret
SPOTIFY_REDIRECT_URL=http://localhost:8080/admin-callback

# New variable for Discord Webhook (optional)
DISCORD_WEBHOOK_URL=https://discord.com/api/webhooks/YOUR_WEBHOOK_URL
```

### 2. Admin Login via Discord

Connecting or replacing the Spotify token is restricted to admins who sign in
with Discord. Without this configuration `/login` and `/admin` stay locked.

1. Open the [Discord Developer Portal](https://discord.com/developers/applications) and create a new application.
2. Under **OAuth2**, copy the **Client ID** and reset/copy the **Client Secret**.
3. Under **OAuth2 → Redirects**, add `https://yourdomain.com/auth/discord/callback`
   (and `http://localhost:8080/auth/discord/callback` for local development).
4. Find your Discord user ID: enable *Developer Mode* in Discord (Settings → Advanced),
   then right-click your name → *Copy User ID*.
5. Set the environment variables:

```bash
DISCORD_CLIENT_ID=123456789012345678
DISCORD_CLIENT_SECRET=...
ADMIN_DISCORD_IDS=111111111111111111,222222222222222222
SESSION_SECRET=$(openssl rand -hex 32)
PUBLIC_URL=https://yourdomain.com
```

The bot/webhook part of Discord is not needed; the app only requests the `identify` scope.

### 3. Adjust Redirect URL

Make sure the redirect URL is configured in your Spotify Developer Dashboard:
- Add `http://localhost:8080/admin-callback` (for local development)
- For production: `https://yourdomain.com/admin-callback`

### 4. Initial Login

1. Start the server
2. Navigate to `http://localhost:8080/admin` and sign in with Discord
3. Click **Reconnect Spotify account** and sign in with your Spotify account
4. You will be redirected back to the admin page
5. The token is now available for all users

### Admin Page (`/admin`)

After signing in with an allowlisted Discord account, the admin page shows:

- whether the Spotify token is valid and when the access token expires (with countdown)
- until when the **refresh token** is valid. Spotify refresh tokens expire 180 days after you
  connect Spotify, and refreshing does not extend that
  ([Spotify announcement](https://developer.spotify.com/blog/2026-06-18-refresh-token-expiration)).
  Spotify doesn't return this date, so the server stores the connect time (`authorized_at` in
  `data/spotify_token.json`). For a token connected before this was tracked the date shows as unknown
  until you reconnect once. A Discord webhook warning is sent 14 and 3 days before expiry.
- **Album banners**: highlights up to three albums at the top of the start page for 30 days each, optionally
  different ones per browser language (stored in `data/banner.json`,
  `GET`/`POST`/`PATCH`/`DELETE /api/admin/banner`)
- **Battle of the day**: turns the daily album suggestion on the start page on or off (on by default; stored in
  `data/daily.json`, `GET`/`PUT /api/admin/daily`)
- **Spotify cache**: how many album and search requests were answered from memory, how many went to Spotify and
  how many entries are stored now, and how many albums were loaded in advance because the start page showed
  them (`GET /api/admin/cache`). These are plain counts in memory, without any
  information about visitors, and start at 0 whenever the server restarts
- **Refresh token now**: refreshes the access token with the stored refresh token
- **Reconnect Spotify account**: runs the Spotify OAuth flow again and replaces the token
  (locked while the current token still works, unless the refresh token expires within 14 days or its
  expiry is unknown; `/login` then redirects back with `error=token_valid`)
- **Featured artists**: the artists suggested on the start page (stored in `data/featured_artists.json`).
  The selection changes every hour. Pinned artists are always included, and artists with a language are only
  shown to visitors whose browser uses that language (at least one of them per selection, if there is room).
  Artists with a season (summer, Halloween, Christmas) are only shown at that time of the year and get up to two
  places then. An optional album name limits the suggestions to matching albums

Admin endpoints: `GET /auth/discord/login`, `GET /auth/discord/callback`, `POST /auth/logout`,
`GET /api/admin/me`, `GET /api/admin/status`, `POST /api/admin/refresh-token`,
`GET`/`POST /api/admin/featured`, `GET /api/admin/artists`.

## How It Works

### Token Management

- **Persistent Storage**: The token is stored in `./data/spotify_token.json` and persists across Docker restarts
- **Auto-Refresh**: The token is automatically renewed 5 minutes before expiration
- **Background Process**: A background routine checks the token every minute and refreshes it when needed
- **Docker**: `docker-compose.yml` mounts `./data` next to it into the container, so the token file stays on the host
- A valid token is automatically used for every API request

### Startup Behavior

When the server starts:
1. It checks if a saved token exists in `./data/spotify_token.json`
2. If found, the token is loaded into memory
3. If the token is expired or about to expire, it's automatically refreshed using the refresh token
4. If no token is found or refresh fails, you need to authenticate once via `/login`

### Discord Notification

When the token cannot be renewed, a message is sent to the Discord webhook:

```
⚠️ Spotify token has expired and could not be refreshed. Please re-authenticate at /admin
```

Additionally, Discord notifications are sent for:
- ✅ **Successful token acquisition**: When a new token is obtained via `/login`
- 🎨 **Image generation**: When a ranking image is created, including:
  - Title of the ranking
  - Number of items
  - Direct link to the generated image (with preview embed)

### Frontend Behavior

- **Without Token**: Shows "No function available" - Search buttons are disabled
- **With Token**: Normal functionality - Search and all features are available

## Security Notes

⚠️ **Important**: 
- `/login` and `/admin-callback` require a Discord admin session; both OAuth flows use a `state` parameter
- Admin sessions are HMAC-signed, HttpOnly, SameSite=Lax cookies valid for 12 hours
- The token is stored in `./data/spotify_token.json` with restricted file permissions (0600)
- The token file is persisted in `./data` on the host and survives container restarts
- The refresh token allows automatic token renewal without requiring re-authentication
- **One-time setup**: After the initial login, the token is automatically maintained indefinitely

## Monitoring

You can check the token status at any time:

```bash
curl http://localhost:8080/api/token-status
```

Response:
```json
{
  "hasToken": true,
  "expiry": "2025-12-31T14:30:00Z"
}
```

## Troubleshooting

### Token Has Expired

1. Navigate to `/admin` and sign in with Discord
2. Click **Reconnect Spotify account**
3. The token will be updated

### Discord Notifications Not Working

- Check the `DISCORD_WEBHOOK_URL` in the `.env` file
- Test the webhook manually
- Check the server logs

### Search Is Disabled

- Check the token status via `/api/token-status`
- Re-authenticate via `/admin` if necessary
- Verify the Spotify credentials in the `.env` file
