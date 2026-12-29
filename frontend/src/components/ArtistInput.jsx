import { useEffect, useRef, useState } from 'react'
import { getJSON } from './Admin'

const DEBOUNCE_MS = 300
const MIN_LENGTH = 2

// Text field that suggests matching Spotify artists while typing
function ArtistInput({ value, onChange, onSelect, ...inputProps }) {
  const [query, setQuery] = useState('') // what to search for; empty: list closed
  const [found, setFound] = useState(null)
  const [message, setMessage] = useState('')
  const [active, setActive] = useState(-1)
  const listRef = useRef(null)

  useEffect(() => {
    setFound(null)
    setMessage('')
    setActive(-1)
    if (query.length < MIN_LENGTH) return
    let outdated = false
    const timer = setTimeout(async () => {
      const res = await getJSON(`/api/admin/artists?q=${encodeURIComponent(query)}`).catch(() => ({ ok: false }))
      if (outdated) return
      if (!res.ok) setMessage('Suggestions could not be loaded.')
      else if (res.body.artists.length === 0) setMessage('No artists found.')
      else setFound(res.body.artists)
    }, DEBOUNCE_MS)
    // A slow answer must not replace the suggestions for newer text
    return () => {
      outdated = true
      clearTimeout(timer)
    }
  }, [query])

  useEffect(() => {
    listRef.current?.children[active]?.scrollIntoView({ block: 'nearest' })
  }, [active])

  const close = () => setQuery('')
  const select = (artist) => {
    onSelect(artist.name)
    close()
  }

  const handleKeyDown = (e) => {
    if (e.key === 'Escape') {
      close()
    } else if (found && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      e.preventDefault()
      const step = e.key === 'ArrowDown' ? 1 : -1
      setActive((prev) => Math.min(Math.max(prev + step, 0), found.length - 1))
    } else if (e.key === 'Enter' && found?.[active]) {
      e.preventDefault()
      select(found[active])
    }
  }

  return (
    <div className="artist-input">
      <input
        {...inputProps}
        type="text"
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={Boolean(found)}
        aria-controls="artist-suggestions"
        aria-activedescendant={active >= 0 ? `artist-suggestion-${active}` : undefined}
        value={value}
        onChange={(e) => {
          onChange(e)
          setQuery(e.target.value.trim())
        }}
        onKeyDown={handleKeyDown}
        onBlur={close}
      />
      {found && (
        <ul id="artist-suggestions" role="listbox" aria-label="Artists" className="artist-suggestions" ref={listRef}>
          {found.map((artist, i) => (
            <li
              key={artist.name}
              id={`artist-suggestion-${i}`}
              role="option"
              aria-selected={i === active}
              // Keep the focus in the text field, or the list would close before the click
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => select(artist)}
            >
              {artist.image ? <img src={artist.image} alt="" /> : <span className="artist-no-image" aria-hidden="true">♪</span>}
              <span>{artist.name}</span>
            </li>
          ))}
        </ul>
      )}
      {message && <div className="artist-suggestions artist-message" role="status">{message}</div>}
    </div>
  )
}

export default ArtistInput
