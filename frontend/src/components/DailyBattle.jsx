import { useState, useEffect } from 'react'
import api from '../utils/api'
import { coverUrl } from './SearchColumn'

const MIN_RELOAD_MS = 60 * 1000

// The same album for every visitor, changes once a day
function DailyBattle({ onSelectAlbum }) {
  const [daily, setDaily] = useState(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    let timer
    let unmounted = false
    const load = async () => {
      const res = await api('/api/daily')
      if (unmounted) return
      if (!res.album?.id) {
        setFailed(true)
        return
      }
      setDaily(res)
      // Switch to the next album if the page is still open then. The minimum
      // keeps a wrong clock on the device from causing constant requests.
      timer = setTimeout(load, Math.max(new Date(res.next) - Date.now(), MIN_RELOAD_MS))
    }
    load()
    return () => {
      unmounted = true
      clearTimeout(timer)
    }
  }, [])

  // The search below works without it, so no error message
  if (failed) return null

  const album = daily?.album
  const nextTime =
    daily && new Date(daily.next).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })

  return (
    <section className="card daily" aria-labelledby="daily-title" aria-busy={!album}>
      {album ? <img className="daily-cover" src={coverUrl(album)} alt="" /> : <span className="daily-cover" />}
      <div className="daily-text">
        <h3 id="daily-title" className="daily-label">Battle of the day</h3>
        <strong className="daily-album">{album ? album.name : '\u00a0'}</strong>
        <span className="daily-info">{album ? album.artists.map((a) => a.name).join(', ') : '\u00a0'}</span>
        <span className="daily-info">
          {album ? `Same album for everyone. Next one at ${nextTime}.` : '\u00a0'}
        </span>
      </div>
      <button
        type="button"
        className="daily-start"
        onClick={() => onSelectAlbum({ ...album, type: 'album' })}
        disabled={!album}
      >
        Start battle
      </button>
    </section>
  )
}

export default DailyBattle
