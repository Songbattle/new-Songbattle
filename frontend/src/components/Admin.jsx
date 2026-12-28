import BannerSettings from './BannerSettings'
import { useEffect, useState, useCallback } from 'react'
import FeaturedArtists from './FeaturedArtists'

const ERROR_MESSAGES = {
  login_required: 'Please sign in with Discord first.',
  not_configured: 'Admin login is not configured on the server (DISCORD_CLIENT_ID, DISCORD_CLIENT_SECRET, ADMIN_DISCORD_IDS).',
  invalid_state: 'The login request expired or was tampered with. Please try again.',
  cancelled: 'Discord login was cancelled.',
  discord_failed: 'Discord login failed. Please try again.',
  forbidden: 'This Discord account is not an admin.',
  spotify_cancelled: 'Spotify connection was cancelled.',
  spotify_failed: 'Spotify connection failed. Check the server logs.',
  token_valid: 'The current Spotify token still works, so reconnecting is locked.',
}

export async function getJSON(path, options = {}) {
  const res = await fetch(path, { credentials: 'same-origin', ...options })
  let body = {}
  try {
    body = await res.json()
  } catch {
    /* ignore */
  }
  return { ok: res.ok, status: res.status, body }
}

function formatRemaining(expiry, now) {
  const ms = new Date(expiry).getTime() - now
  if (ms <= 0) return 'expired'
  const min = Math.floor(ms / 60000)
  const sec = Math.floor((ms % 60000) / 1000)
  if (min >= 60) return `in ${Math.floor(min / 60)} h ${min % 60} min`
  return `in ${min} min ${sec.toString().padStart(2, '0')} s`
}

function formatDaysLeft(expiry, now) {
  const ms = new Date(expiry).getTime() - now
  if (ms <= 0) return 'expired'
  const days = Math.floor(ms / 86400000)
  if (days >= 1) return `in ${days} day${days === 1 ? '' : 's'}`
  return `in ${Math.floor(ms / 3600000)} h`
}

function Admin() {
  const [me, setMe] = useState(null)
  const [status, setStatus] = useState(null)
  const [notice, setNotice] = useState(null)
  const [busy, setBusy] = useState(false)
  const [now, setNow] = useState(Date.now())

  const loadStatus = useCallback(async () => {
    const res = await getJSON('/api/admin/status')
    if (res.ok) {
      setStatus(res.body)
    } else if (res.status === 401) {
      setMe((m) => (m ? { ...m, authenticated: false } : m))
    }
  }, [])

  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    const err = params.get('error')
    if (err) setNotice({ type: 'warning', message: ERROR_MESSAGES[err] || 'Something went wrong.' })
    if (params.get('spotify') === 'success') setNotice({ type: 'success', message: 'Spotify connected. New token stored.' })
    if (err || params.get('spotify')) window.history.replaceState({}, '', '/admin')

    getJSON('/api/admin/me').then((res) => {
      setMe(res.body)
      if (res.body.authenticated) loadStatus()
    })
  }, [loadStatus])

  // Tick every second for the countdown, reload status every 30 s.
  useEffect(() => {
    if (!me?.authenticated) return
    const tick = setInterval(() => setNow(Date.now()), 1000)
    const poll = setInterval(loadStatus, 30000)
    return () => {
      clearInterval(tick)
      clearInterval(poll)
    }
  }, [me?.authenticated, loadStatus])

  const refreshToken = async () => {
    setBusy(true)
    const res = await getJSON('/api/admin/refresh-token', { method: 'POST' })
    setBusy(false)
    if (res.ok) {
      setNotice({ type: 'success', message: 'Token refreshed.' })
    } else {
      setNotice({ type: 'warning', message: res.body.error || 'Token refresh failed.' })
    }
    loadStatus()
  }

  const logout = async () => {
    await getJSON('/auth/logout', { method: 'POST' })
    setMe((m) => ({ ...m, authenticated: false, user: undefined }))
    setStatus(null)
  }

  const token = status?.token

  return (
    <div className="admin-page">
      <div className="admin-container">
        <div className="admin-header">
          <h1>Admin</h1>
          <a href="/" className="privacy-link">← Back to Songbattle</a>
        </div>

        {notice && <div className={`admin-notice ${notice.type}`}>{notice.message}</div>}

        {!me && <p className="muted">Loading…</p>}

        {me && !me.authenticated && (
          <section className="admin-section">
            <p>Sign in with an allowlisted Discord account to manage the Spotify connection.</p>
            {me.configured ? (
              <a className="admin-button discord" href="/auth/discord/login">Sign in with Discord</a>
            ) : (
              <p className="muted">{ERROR_MESSAGES.not_configured}</p>
            )}
          </section>
        )}

        {me?.authenticated && (
          <>
            <section className="admin-section admin-user">
              {me.user?.avatarUrl && <img src={me.user.avatarUrl} alt="" />}
              <span>Signed in as <strong>{me.user?.username}</strong></span>
              <button className="admin-button secondary" onClick={logout}>Sign out</button>
            </section>

            <BannerSettings />

            <section className="admin-section">
              <h2>Spotify token</h2>
              {!token && <p className="muted">Loading…</p>}
              {token && (
                <>
                  <p>
                    Status:{' '}
                    <strong className={token.hasToken ? 'ok' : 'bad'}>
                      {token.hasToken ? 'valid' : 'no valid token'}
                    </strong>
                    {token.mockMode && <span className="muted"> (mock mode, no Spotify credentials set)</span>}
                  </p>
                  <p>
                    Refresh token valid until:{' '}
                    {token.refreshTokenExpiry ? (
                      <>
                        <strong className={new Date(token.refreshTokenExpiry).getTime() - now < 14 * 86400000 ? 'bad' : 'ok'}>
                          {new Date(token.refreshTokenExpiry).toLocaleDateString()}
                        </strong>{' '}
                        <span className="muted">
                          ({formatDaysLeft(token.refreshTokenExpiry, now)}, connected{' '}
                          {new Date(token.authorizedAt).toLocaleDateString()})
                        </span>
                      </>
                    ) : (
                      <span className="muted">
                        unknown. Spotify refresh tokens last {token.refreshTokenLifetimeDays} days after connecting, but this
                        token was connected before the date was recorded. Reconnect once to start tracking it.
                      </span>
                    )}
                  </p>
                  {token.expiry && (
                    <p>
                      Access token expires: <strong>{new Date(token.expiry).toLocaleString()}</strong>{' '}
                      <span className="muted">({formatRemaining(token.expiry, now)})</span>
                    </p>
                  )}
                  <p className="muted">
                    Access tokens last one hour and are refreshed automatically with the stored refresh token
                    {token.hasRefreshToken ? '.' : ', but no refresh token is stored. Reconnect Spotify.'}
                  </p>
                  <div className="admin-actions">
                    <button className="admin-button" onClick={refreshToken} disabled={busy || !token.hasRefreshToken}>
                      {busy ? 'Refreshing…' : 'Refresh token now'}
                    </button>
                    {token.canReconnect ? (
                      <a className="admin-button secondary" href="/login">Reconnect Spotify account</a>
                    ) : (
                      <button className="admin-button secondary" disabled title="Locked while the current token works">
                        Reconnect Spotify account
                      </button>
                    )}
                  </div>
                  {!token.canReconnect && (
                    <p className="muted">
                      Reconnecting is locked while the current token works. It unlocks 14 days before the refresh token
                      expires.
                    </p>
                  )}
                </>
              )}
            </section>

            <FeaturedArtists />

            <section className="admin-section">
              <h2>Last {status?.images?.length || 0} generated images</h2>
              {status?.images?.length === 0 && <p className="muted">No images generated yet.</p>}
              <div className="admin-images">
                {status?.images?.map((img) => (
                  <a key={img.name} href={img.url} target="_blank" rel="noreferrer" className="admin-image">
                    <img src={img.url} alt={img.name} loading="lazy" />
                    <span className="muted">{new Date(img.createdAt).toLocaleString()}</span>
                  </a>
                ))}
              </div>
            </section>
          </>
        )}
      </div>
    </div>
  )
}

export default Admin
