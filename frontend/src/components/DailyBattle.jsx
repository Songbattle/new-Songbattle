import { useState, useEffect } from 'react'
import api from '../utils/api'
import { coverUrl } from './SearchColumn'

const MIN_RELOAD_MS = 60 * 1000

// The same album for every visitor, changes once a day
function DailyBattle({ onSelectAlbum }) {
  const [daily, setDaily] = useState(null)

  useEffect(() => {
    let timer
    let unmounted = false
    const load = async () => {
      const res = await api('/api/daily')
      if (unmounted) return
      // Turned off by the admin, or Spotify can't be reached
      if (!res.album?.id) {
        setDaily(null)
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

  if (!daily) return null

  const { album } = daily
  const nextTime = new Date(daily.next).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })

  return (
    <section className="card daily" aria-labelledby="daily-title">
      <img className="daily-cover" src={coverUrl(album)} alt="" />
      <div className="daily-text">
        <h3 id="daily-title" className="daily-label">Battle of the day</h3>
        <strong className="daily-album">{album.name}</strong>
        <span className="daily-info">{album.artists.map((a) => a.name).join(', ')}</span>
        <span className="daily-info">Same album for everyone. Next one at {nextTime}.</span>
      </div>
      <button type="button" className="daily-start" onClick={() => onSelectAlbum({ ...album, type: 'album' })}>
        Start battle
      </button>
    </section>
  )
}

export default DailyBattle
