import { useEffect, useState } from 'react'
import api from '../utils/api'
import { getJSON } from './Admin'
import LanguageSelect, { languageNames } from './LanguageSelect'

const MAX_PER_LANGUAGE = 3
const OTHERS = 'All other languages'

function BannerRow({ banner, busy, onSave, onRemove }) {
  const [label, setLabel] = useState(banner.label)
  const audience = banner.language ? languageNames.of(banner.language) : OTHERS

  // Choosing the album again can change its text, too
  useEffect(() => setLabel(banner.label), [banner.label])

  const submit = async (e) => {
    e.preventDefault()
    // The server trims the text and fills in the default
    const saved = await onSave(label)
    if (saved) setLabel(saved)
  }

  return (
    <div className="banner-row">
      {banner.cover && <img src={banner.cover} alt="" />}
      <span className="banner-row-text">
        <strong>{banner.name}</strong>
        <span className="muted">{banner.artist}</span>
        <span className="muted">Until {new Date(banner.expires).toLocaleDateString()}</span>
      </span>
      <form className="banner-label-form" onSubmit={submit}>
        <input
          type="text"
          placeholder="New album"
          aria-label={`Text above ${banner.name} (${audience})`}
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          maxLength={60}
          autoComplete="off"
        />
        <button type="submit" className="admin-button" disabled={busy || label === banner.label}>Save</button>
      </form>
      <LanguageSelect
        emptyLabel={OTHERS}
        value={banner.language}
        // Also saves text that was typed but not saved yet
        onChange={(newLanguage) => onSave(label, newLanguage)}
        disabled={busy}
        label={`Show ${banner.name} to`}
      />
      <button
        type="button"
        className="admin-button secondary"
        aria-label={`Remove ${banner.name} (${audience})`}
        onClick={onRemove}
        disabled={busy}
      >
        Remove
      </button>
    </div>
  )
}

// Lets the admin choose the albums highlighted on the start page
function BannerSettings() {
  const [banners, setBanners] = useState(null)
  const [query, setQuery] = useState('')
  const [label, setLabel] = useState('')
  const [language, setLanguage] = useState('')
  const [results, setResults] = useState(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    getJSON('/api/admin/banner')
      .then((res) => {
        if (res.ok) setBanners(res.body.banners)
        else setError('The banners could not be loaded.')
      })
      .catch(() => setError('The banners could not be loaded.'))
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

  // Resolves to the new banners, or null if saving failed
  const save = async (method, data) => {
    setBusy(true)
    setError('')
    try {
      const res = await getJSON('/api/admin/banner', {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(data),
      })
      if (res.ok) {
        setBanners(res.body.banners)
        return res.body.banners
      }
      setError(res.body.error || 'The banner could not be saved.')
    } catch {
      setError('The banner could not be saved.')
    } finally {
      setBusy(false)
    }
    return null
  }

  const choose = async (album) => {
    if (await save('POST', { id: album.id, label, language })) {
      setResults(null)
      setQuery('')
      setLabel('')
    }
  }

  const edit = async ({ id, language }, text, newLanguage = language) => {
    const next = await save('PATCH', { id, language, label: text, newLanguage })
    return next?.find((b) => b.id === id && b.language === language)?.label
  }

  // Choosing a shown album again renews its 30 days
  const isShown = (album) => banners?.some((b) => b.id === album.id && b.language === language)
  const full = (banners || []).filter((b) => b.language === language).length >= MAX_PER_LANGUAGE

  return (
    <section className="admin-section">
      <h2>Album banners</h2>
      <p className="muted">
        Highlights up to {MAX_PER_LANGUAGE} albums at the top of the start page, for example new releases. Each
        disappears after 30 days. A browser language can have its own banners; all others see the ones for all other
        languages.
      </p>
      {error && <div className="admin-notice warning" role="alert">{error}</div>}
      {banners?.length === 0 && <p>No banner is shown.</p>}
      {banners?.map((banner) => (
        <BannerRow
          key={`${banner.language}/${banner.id}`}
          banner={banner}
          busy={busy}
          onSave={(...changes) => edit(banner, ...changes)}
          onRemove={() => save('DELETE', { id: banner.id, language: banner.language })}
        />
      ))}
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
        <LanguageSelect
          emptyLabel={OTHERS}
          value={language}
          onChange={setLanguage}
          disabled={busy}
          label="Show the banner to"
        />
        <button type="submit" className="admin-button" disabled={busy || !query.trim()}>Search</button>
      </form>
      {full && results?.length > 0 && (
        <p className="muted">This language already has {MAX_PER_LANGUAGE} banners. Remove one first.</p>
      )}
      {results?.length === 0 && <p className="muted">No albums found.</p>}
      {results?.map((album) => (
        <div key={album.id} className="banner-row">
          {album.images?.length > 0 && <img src={album.images[album.images.length - 1].url} alt="" />}
          <span className="banner-row-text">
            <strong>{album.name}</strong>
            <span className="muted">{album.artists?.map((a) => a.name).join(', ')}</span>
          </span>
          <button type="button" className="admin-button" onClick={() => choose(album)} disabled={busy || (full && !isShown(album))}>
            Show as banner
          </button>
        </div>
      ))}
    </section>
  )
}

export default BannerSettings
