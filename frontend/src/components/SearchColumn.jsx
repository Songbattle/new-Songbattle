import { useState, useEffect, useRef } from 'react'
import api from '../utils/api'

const PAGE_LIMIT = 10 // Spotify's maximum for search in development mode
const DEBOUNCE_MS = 250
const CACHE_MAX = 100

// Kept outside the component so that coming back from an album shows the
// previous search again, without loading it a second time.
const cache = new Map()
let lastSearch = { query: '', page: 0 }

async function loadAlbums(query, page, limit) {
  const key = JSON.stringify([query.toLowerCase(), page, limit])
  if (cache.has(key)) return cache.get(key)

  const offset = page * limit
  const res = await api(`/api/search?album=${encodeURIComponent(query)}&offset=${offset}&limit=${limit}`)
  if (!res.albums) throw new Error('Search failed')

  // A battle needs at least 2 tracks
  const items = (res.albums.items || []).filter((it) => it && it.id && Number(it.total_tracks) >= 2)
  const result = { items, offset, limit, total: res.albums.total || 0 }
  if (cache.size >= CACHE_MAX) cache.delete(cache.keys().next().value)
  cache.set(key, result)
  return result
}

// Smallest cover that is still sharp on high-resolution screens
export function coverUrl(item) {
  const images = item.images || []
  const fitting = images.filter((img) => img.width >= 128).sort((a, b) => a.width - b.width)
  return (fitting[0] || images[0])?.url || `https://picsum.photos/seed/${item.id}/128`
}

function SearchColumn({ onSelect, disabled, defaultQuery, defaultLimit }) {
  const [input, setInput] = useState(lastSearch.query)
  // What should be shown; an empty query stands for the default albums
  const [search, setSearch] = useState(lastSearch)
  // What is shown; stays visible until the next search has been answered
  const [shown, setShown] = useState(null)
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)
  const debounceTimer = useRef(null)
  const inputRef = useRef(null)

  useEffect(() => () => clearTimeout(debounceTimer.current), [])

  useEffect(() => {
    lastSearch = search
    if (disabled) {
      setLoading(false)
      return
    }
    let outdated = false
    setLoading(true)
    setFailed(false)
    loadAlbums(search.query || defaultQuery, search.page, search.query ? PAGE_LIMIT : defaultLimit)
      .then((result) => {
        if (!outdated) setShown({ ...result, query: search.query })
      })
      .catch(() => {
        if (!outdated) setFailed(true)
      })
      .finally(() => {
        if (!outdated) setLoading(false)
      })
    // A slow answer must not replace the results of a newer search
    return () => {
      outdated = true
    }
  }, [search, disabled, defaultQuery, defaultLimit])

  const searchFor = (value) => {
    clearTimeout(debounceTimer.current)
    const query = value.trim()
    setSearch((prev) => (prev.query === query ? prev : { query, page: 0 }))
  }

  const handleInputChange = (e) => {
    const value = e.target.value
    setInput(value)
    clearTimeout(debounceTimer.current)
    if (!value.trim()) {
      searchFor('')
    } else {
      debounceTimer.current = setTimeout(() => searchFor(value), DEBOUNCE_MS)
    }
  }

  const handleSubmit = (e) => {
    e.preventDefault()
    if (failed) retry()
    searchFor(input)
    // Close the on-screen keyboard, it covers the results
    if (window.matchMedia('(pointer: coarse)').matches) inputRef.current?.blur()
  }

  const retry = () => setSearch((prev) => ({ ...prev }))
  const goToPage = (page) => setSearch((prev) => ({ ...prev, page }))

  const pagerReady = shown && shown.query === search.query
  const rangeEnd = shown ? Math.min(shown.offset + shown.limit, shown.total) : 0

  return (
    <div style={{ flex: 1, minWidth: 0 }}>
      <label htmlFor="album-search" style={{ display: 'block', fontSize: '12px', color: 'var(--muted)' }}>
        Albums
      </label>
      <form className="search-form" role="search" onSubmit={handleSubmit}>
        <div className="search-field">
          <input
            id="album-search"
            ref={inputRef}
            type="text"
            placeholder="Search album..."
            value={input}
            onChange={handleInputChange}
            autoComplete="off"
            enterKeyHint="search"
            disabled={disabled}
          />
          <span className={`search-spinner${loading ? ' active' : ''}`} aria-hidden="true" />
        </div>
        <button type="submit" disabled={disabled}>
          Search
        </button>
      </form>

      {failed && (
        <div className="search-message" role="alert">
          Search failed.
          <button type="button" className="ghost" onClick={retry}>
            Try again
          </button>
        </div>
      )}

      {!shown && loading && (
        <ul className="album-list search-results" aria-hidden="true">
          {Array.from({ length: defaultLimit }, (_, i) => (
            <li key={i} className="album placeholder">
              <span className="cover" />
              <span className="meta">
                <span className="placeholder-line" />
                <span className="placeholder-line short" />
              </span>
            </li>
          ))}
        </ul>
      )}

      {shown && !failed && !disabled && (
        <div className={`search-results${loading ? ' stale' : ''}`} aria-busy={loading}>
          {shown.items.length === 0 && (
            <div className="search-message" role="status">
              {shown.total > shown.limit
                ? 'No albums with at least 2 tracks on this page.'
                : `No albums found for “${shown.query || defaultQuery}”.`}
            </div>
          )}

          <ul className="album-list">
            {shown.items.map((item) => (
              <li key={item.id}>
                <button type="button" className="album" onClick={() => onSelect({ ...item, type: 'album' })}>
                  <img className="cover" src={coverUrl(item)} alt="" />
                  <span className="meta">
                    <strong>{item.name}</strong>
                    <span className="muted">{item.artists?.map((a) => a.name).join(', ')}</span>
                  </span>
                  <span className="album-select" aria-hidden="true">Select</span>
                </button>
              </li>
            ))}
          </ul>

          {shown.total > 0 && (
            <div className="search-pager">
              <button
                type="button"
                className="ghost"
                onClick={() => goToPage(search.page - 1)}
                disabled={!pagerReady || search.page <= 0}
              >
                Previous
              </button>
              <div>{`${Math.min(shown.offset + 1, shown.total)}–${rangeEnd} of ${shown.total}`}</div>
              <button
                type="button"
                className="ghost"
                onClick={() => goToPage(search.page + 1)}
                disabled={!pagerReady || (search.page + 1) * shown.limit >= shown.total}
              >
                Next
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

export default SearchColumn
