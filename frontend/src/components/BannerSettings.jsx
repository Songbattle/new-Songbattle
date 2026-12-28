import { useEffect, useState } from 'react'
import api from '../utils/api'

// Lets the admin choose the album highlighted on the start page
function BannerSettings() {
  const [banner, setBanner] = useState(null)
  const [query, setQuery] = useState('')
  const [label, setLabel] = useState('')
  const [results, setResults] = useState(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    api('/api/banner').then((res) => setBanner(res.banner || null))
  }, [])

  const search = async (e) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    const res = await api(`/api/search?album=${encodeURIComponent(query.trim())}&limit=5`)
    setBusy(false)
    if (res.albums) setResults((res.albums.items || []).filter((it) => it && it.id && Number(it.total_tracks) >= 2))
    else setError('Search failed.')
  }

  const save = async (options) => {
    setBusy(true)
    setError('')
    try {
      const res = await fetch('/api/admin/banner', { credentials: 'same-origin', ...options })
      const body = await res.json()
      if (res.ok) {
        setBanner(body.banner)
        setResults(null)
        setQuery('')
      } else {
        setError(body.error || 'The banner could not be saved.')
      }
    } catch {
      setError('The banner could not be saved.')
    }
    setBusy(false)
  }

  const choose = (album) =>
    save({
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id: album.id, label }),
    })

  return (
    <section className="admin-section">
      <h2>Album banner</h2>
      <p className="muted">
        Highlights one album at the top of the start page, for example a new release. It disappears after 30 days.
      </p>
      {error && <div className="admin-notice warning" role="alert">{error}</div>}
      {banner ? (
        <div className="banner-row">
          {banner.cover && <img src={banner.cover} alt="" />}
          <span className="banner-row-text">
            <span className="muted">{banner.label}</span>
            <strong>{banner.name}</strong>
            <span className="muted">{banner.artist}</span>
            <span className="muted">Shown until {new Date(banner.expires).toLocaleDateString()}</span>
          </span>
          <button
            type="button"
            className="admin-button secondary"
            onClick={() => save({ method: 'DELETE' })}
            disabled={busy}
          >
            Remove banner
          </button>
        </div>
      ) : (
        <p>No banner is shown.</p>
      )}
      <form className="banner-form" onSubmit={search}>
        <input
          type="text"
          placeholder="Text (New album)"
          aria-label="Text above the album name"
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          maxLength={60}
          autoComplete="off"
        />
        <input
          type="text"
          placeholder="Search album..."
          aria-label="Search album"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          autoComplete="off"
        />
        <button type="submit" className="admin-button" disabled={busy || !query.trim()}>Search</button>
      </form>
      {results?.length === 0 && <p className="muted">No albums found.</p>}
      {results?.map((album) => (
        <div key={album.id} className="banner-row">
          {album.images?.length > 0 && <img src={album.images[album.images.length - 1].url} alt="" />}
          <span className="banner-row-text">
            <strong>{album.name}</strong>
            <span className="muted">{album.artists?.map((a) => a.name).join(', ')}</span>
          </span>
          <button type="button" className="admin-button" onClick={() => choose(album)} disabled={busy}>
            Show as banner
          </button>
        </div>
      ))}
    </section>
  )
}

export default BannerSettings
