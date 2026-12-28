import { useEffect, useState } from 'react'
import { getJSON } from './Admin'
import ArtistInput from './ArtistInput'

const LANGUAGES = ['ar', 'cs', 'da', 'de', 'el', 'en', 'es', 'fi', 'fr', 'he', 'hi', 'hu', 'id', 'it', 'ja', 'ko',
  'nl', 'no', 'pl', 'pt', 'ro', 'ru', 'sv', 'th', 'tr', 'uk', 'vi', 'zh']
const languageNames = new Intl.DisplayNames(['en'], { type: 'language' })

const SEASONS = {
  christmas: 'Christmas (Dec 1–26)',
  halloween: 'Halloween (Oct 15–31)',
  summer: 'Summer (Jun–Aug)',
}

function SeasonSelect({ value, onChange, disabled, label }) {
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} disabled={disabled} aria-label={label}>
      <option value="">All year</option>
      {Object.entries(SEASONS).map(([season, text]) => (
        <option key={season} value={season}>{text}</option>
      ))}
    </select>
  )
}

function LanguageSelect({ value, onChange, disabled, label }) {
  const codes = !value || LANGUAGES.includes(value) ? LANGUAGES : [...LANGUAGES, value]
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} disabled={disabled} aria-label={label}>
      <option value="">Everyone</option>
      {codes.map((code) => (
        <option key={code} value={code}>{languageNames.of(code)}</option>
      ))}
    </select>
  )
}

// Every change is saved right away
function FeaturedArtists() {
  const [artists, setArtists] = useState(null)
  const [name, setName] = useState('')
  const [album, setAlbum] = useState('')
  const [language, setLanguage] = useState('')
  const [season, setSeason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    getJSON('/api/admin/featured')
      .then((res) => {
        if (res.ok) setArtists(res.body.artists)
        else setError('The list could not be loaded.')
      })
      .catch(() => setError('The list could not be loaded.'))
  }, [])

  const save = async (next) => {
    setBusy(true)
    setError('')
    try {
      const res = await getJSON('/api/admin/featured', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ artists: next }),
      })
      if (res.ok) setArtists(res.body.artists)
      else setError(res.body.error || 'The list could not be saved.')
      return res.ok
    } catch {
      setError('The list could not be saved.')
      return false
    } finally {
      setBusy(false)
    }
  }

  const change = (artist, changes) => save(artists.map((a) => (a === artist ? { ...a, ...changes } : a)))
  const remove = (artist) => save(artists.filter((a) => a !== artist))

  const add = async (e) => {
    e.preventDefault()
    if (await save([...artists, { name, album, language, season, pinned: false }])) {
      setName('')
      setAlbum('')
      setLanguage('')
      setSeason('')
    }
  }

  return (
    <section className="admin-section">
      <h2>Featured artists</h2>
      <p className="muted">
        The start page suggests 5 albums by these artists and changes them every hour. Pinned artists are always
        included; visitors can’t see who is pinned. With a language, an artist is only shown to visitors whose browser
        uses it. With a season, an artist is only shown at that time of the year. Fill in an album to suggest only albums
        with that text in their name.
      </p>
      {error && <div className="admin-notice warning" role="alert">{error}</div>}
      {!artists && !error && <p className="muted">Loading…</p>}
      {artists && (
        <>
          <ul className="featured-list">
            {artists.map((artist) => (
              <li key={JSON.stringify([artist.name, artist.album])}>
                <span className="featured-name">
                  {artist.name}
                  {artist.album && <span className="muted"> · {artist.album}</span>}
                </span>
                <SeasonSelect
                  value={artist.season}
                  onChange={(value) => change(artist, { season: value })}
                  disabled={busy}
                  label={`When to show ${artist.name}`}
                />
                <LanguageSelect
                  value={artist.language}
                  onChange={(value) => change(artist, { language: value })}
                  disabled={busy}
                  label={`Show ${artist.name} to`}
                />
                <button
                  type="button"
                  className={`admin-button${artist.pinned ? '' : ' secondary'}`}
                  aria-pressed={artist.pinned}
                  aria-label={`Pin ${artist.name}`}
                  onClick={() => change(artist, { pinned: !artist.pinned })}
                  disabled={busy}
                >
                  {artist.pinned ? 'Pinned' : 'Pin'}
                </button>
                <button
                  type="button"
                  className="admin-button secondary"
                  aria-label={`Remove ${artist.name}`}
                  onClick={() => remove(artist)}
                  disabled={busy}
                >
                  Remove
                </button>
              </li>
            ))}
          </ul>
          <form className="featured-add" onSubmit={add}>
            <ArtistInput
              onSelect={setName}
              placeholder="Add artist..."
              aria-label="Artist name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={100}
              autoComplete="off"
            />
            <input
              type="text"
              placeholder="Album (optional)"
              aria-label="Album name (optional)"
              value={album}
              onChange={(e) => setAlbum(e.target.value)}
              maxLength={100}
              autoComplete="off"
            />
            <SeasonSelect value={season} onChange={setSeason} disabled={busy} label="When to show new artist" />
            <LanguageSelect value={language} onChange={setLanguage} disabled={busy} label="Show new artist to" />
            <button type="submit" className="admin-button" disabled={busy || !name.trim()}>Add</button>
          </form>
        </>
      )}
    </section>
  )
}

export default FeaturedArtists
