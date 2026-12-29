import { useState, useEffect } from 'react'
import api from '../utils/api'

const PERIODS = [
  ['last24h', 'Last 24 hours'],
  ['last7d', 'Last 7 days'],
  ['last30d', 'Last 30 days'],
]

function Stats() {
  const [stats, setStats] = useState(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    api('/api/stats').then((data) => {
      if (typeof data?.total === 'number') setStats(data)
      else setFailed(true)
    })
  }, [])

  const format = (n) => (stats ? n.toLocaleString('en') : '–')
  const since =
    stats &&
    new Date(stats.since).toLocaleDateString('en', {
      year: 'numeric', month: 'long', day: 'numeric', timeZone: 'UTC',
    })

  return (
    <main className="privacy-page stats-page">
      <div className="privacy-container">
        <h1>Statistics</h1>
        <p className="privacy-date">
          {failed ? 'The statistics could not be loaded.' : `Finished battles${since ? ` since ${since}` : ''}`}
        </p>

        <dl className="stats-grid">
          <div className="stats-tile stats-total">
            <dt>Total battles</dt>
            <dd>{format(stats?.total)}</dd>
          </div>
          {PERIODS.map(([key, label]) => (
            <div className="stats-tile" key={key}>
              <dt>{label}</dt>
              <dd>{format(stats?.[key])}</dd>
            </div>
          ))}
        </dl>

        <p className="stats-note">
          We only count how many battles are finished, not who played or which
          album was ranked. Days are counted in UTC.
        </p>

        <div className="privacy-back">
          <a href="/" className="privacy-link">Back to Home</a>
        </div>
      </div>
    </main>
  )
}

export default Stats
