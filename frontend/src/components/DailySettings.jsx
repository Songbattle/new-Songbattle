import { useEffect, useState } from 'react'
import { getJSON } from './Admin'

// Lets the admin turn the battle of the day on and off
function DailySettings() {
  const [enabled, setEnabled] = useState(null) // null: not known yet
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    getJSON('/api/admin/daily')
      .then((res) => {
        if (res.ok) setEnabled(res.body.enabled)
        else setError('The setting could not be loaded.')
      })
      .catch(() => setError('The setting could not be loaded.'))
  }, [])

  const toggle = async () => {
    setBusy(true)
    setError('')
    try {
      const res = await getJSON('/api/admin/daily', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ enabled: !enabled }),
      })
      if (res.ok) setEnabled(res.body.enabled)
      else setError(res.body.error || 'The setting could not be saved.')
    } catch {
      setError('The setting could not be saved.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="admin-section">
      <h2>Battle of the day</h2>
      <p className="muted">
        Suggests one album per day on the start page, the same for every visitor. It is shown below the album banners.
      </p>
      {error && <div className="admin-notice warning" role="alert">{error}</div>}
      {enabled !== null && (
        <>
          <p>
            Status: <strong className={enabled ? 'ok' : 'bad'}>{enabled ? 'on' : 'off'}</strong>
          </p>
          <div className="admin-actions">
            <button type="button" className={`admin-button${enabled ? ' secondary' : ''}`} onClick={toggle} disabled={busy}>
              {enabled ? 'Turn off' : 'Turn on'}
            </button>
          </div>
        </>
      )}
    </section>
  )
}

export default DailySettings
