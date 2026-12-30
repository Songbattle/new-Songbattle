import { useEffect, useState } from 'react'
import { getJSON } from './Admin'

const ROWS = [
  ['albums', 'Albums'],
  ['searches', 'Searches'],
]

const format = (n) => n.toLocaleString('en')

function share({ hits, requests }) {
  const total = hits + requests
  return total ? `${Math.floor((hits / total) * 100)}%` : '–'
}

// Shows how many Spotify requests the server's cache saves
function CacheStats() {
  const [cache, setCache] = useState(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    let active = true
    const load = async () => {
      const res = await getJSON('/api/admin/cache').catch(() => null)
      if (!active) return
      if (res?.ok) setCache(res.body)
      setFailed(!res?.ok)
    }
    load()
    const poll = setInterval(load, 30000)
    return () => {
      active = false
      clearInterval(poll)
    }
  }, [])

  return (
    <section className="admin-section">
      <h2>Spotify cache</h2>
      {failed && <div className="admin-notice warning" role="alert">The cache counts could not be loaded.</div>}
      {!cache && !failed && <p className="muted">Loading…</p>}
      {cache && (
        <>
          <table className="cache-table">
            <thead>
              <tr>
                <td />
                <th scope="col">From cache</th>
                <th scope="col">From Spotify</th>
                <th scope="col">Saved</th>
                <th scope="col">Stored now</th>
              </tr>
            </thead>
            <tbody>
              {ROWS.map(([key, label]) => (
                <tr key={key}>
                  <th scope="row">{label}</th>
                  <td>{format(cache[key].hits)}</td>
                  <td>{format(cache[key].requests)}</td>
                  <td><strong className="ok">{share(cache[key])}</strong></td>
                  <td>{format(cache[key].stored)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="muted">
            Counted since the server started on {new Date(cache.since).toLocaleString()}. Albums are kept for{' '}
            {cache.albums.hours} h, searches for {cache.searches.hours} h. Albums loaded in advance for the start page:{' '}
            {format(cache.preloaded)}. Another {format(cache.otherRequests)}{' '}
            {cache.otherRequests === 1 ? 'request' : 'requests'} went to Spotify for things this cache does not
            cover, such as start page suggestions and further search pages.
          </p>
        </>
      )}
    </section>
  )
}

export default CacheStats
