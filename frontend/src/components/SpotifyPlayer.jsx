import { useSyncExternalStore } from 'react'

// Spotify's player sets cookies and receives the visitor's IP address, so it is
// only loaded after a click. That click counts for all players until the page is
// reloaded; it is deliberately not stored in the browser.
let allowed = false
const listeners = new Set()

function subscribe(listener) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

function allowPlayers() {
  allowed = true
  listeners.forEach((listener) => listener())
}

function SpotifyPlayer({ track }) {
  const show = useSyncExternalStore(subscribe, () => allowed)

  if (!show) {
    return (
      <div className="player-consent">
        <button type="button" className="ghost" onClick={allowPlayers}>
          ▶ Load Spotify players
        </button>
        <small>
          Sends data such as your IP address to Spotify, which may set cookies.{' '}
          <a href="/privacy" target="_blank" rel="noopener noreferrer">Privacy</a>
        </small>
      </div>
    )
  }

  return (
    <iframe
      className="player"
      title={`Spotify player: ${track.name}`}
      src={`https://open.spotify.com/embed/track/${track.id}?utm_source=generator&theme=0`}
      width="100%"
      height="80"
      allowFullScreen
      allow="autoplay; clipboard-write; encrypted-media; fullscreen; picture-in-picture"
      loading="lazy"
    ></iframe>
  )
}

export default SpotifyPlayer
