import { useState, useEffect, useRef } from 'react'
import api from '../utils/api'

// The operator's details come from the server's environment variables
// (IMPRINT_*), never put them in the code.
const TURNSTILE_SCRIPT = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'

const loadTurnstile = () =>
  new Promise((resolve, reject) => {
    if (window.turnstile) return resolve(window.turnstile)
    const script = document.createElement('script')
    script.src = TURNSTILE_SCRIPT
    script.onload = () => (window.turnstile ? resolve(window.turnstile) : reject(new Error('blocked')))
    script.onerror = () => reject(new Error('blocked'))
    document.head.appendChild(script)
  })

function Imprint() {
  const [imprint, setImprint] = useState(null)
  const [failed, setFailed] = useState(false)
  const widgetRef = useRef(null)

  useEffect(() => {
    let cancelled = false
    let removeWidget = () => {}
    const fail = () => !cancelled && setFailed(true)

    // The server only answers with this header, to keep simple bots out
    const loadDetails = (token) =>
      fetch('/api/imprint', {
        headers: { 'X-Imprint-Request': '1', ...(token && { 'X-Turnstile-Token': token }) },
      })
        .then((r) => (r.ok ? r.json() : Promise.reject(new Error(r.status))))
        .then((data) => {
          if (cancelled) return
          setImprint(data)
          setFailed(false)
          removeWidget()
        })
        .catch(fail)

    api('/api/config').then(async (cfg) => {
      if (cancelled) return
      if (!cfg?.imprint) return fail()
      if (!cfg.turnstile_site_key) return loadDetails()
      try {
        const turnstile = await loadTurnstile()
        if (cancelled) return
        const id = turnstile.render(widgetRef.current, {
          sitekey: cfg.turnstile_site_key,
          action: 'imprint', // the server only accepts tokens with this action
          theme: 'dark',
          appearance: 'interaction-only', // stays invisible unless a click is needed
          'refresh-expired': 'never', // the token is used right away
          callback: loadDetails,
          'error-callback': fail,
          'unsupported-callback': fail,
        })
        removeWidget = () => {
          turnstile.remove(id)
          removeWidget = () => {}
        }
      } catch {
        fail()
      }
    })

    return () => {
      cancelled = true
      removeWidget()
    }
  }, [])

  return (
    <main className="privacy-page">
      <div className="privacy-container">
        <h1>Imprint (Impressum)</h1>
        <p className="privacy-date">Legal notice</p>

        {!imprint && (
          <section className="privacy-section">
            {failed ? (
              <>
                <p>
                  The details could not be loaded. If you use a content blocker, please allow
                  challenges.cloudflare.com for this page: it is used to keep bots out.
                </p>
                <button onClick={() => window.location.reload()}>Try again</button>
              </>
            ) : (
              <p role="status">Loading the details…</p>
            )}
          </section>
        )}
        <div ref={widgetRef} />

        {imprint && (
          <>
            <section className="privacy-section">
              <h2>Operator of this website</h2>
              <address className="imprint-address">
                {imprint.name}<br />
                {imprint.street}<br />
                {imprint.city}
                {imprint.country && <><br />{imprint.country}</>}
              </address>
            </section>

            <section className="privacy-section">
              <h2>Contact</h2>
              <p>
                Email:{' '}
                <a href={`mailto:${imprint.email}`} className="privacy-link">{imprint.email}</a>
                {imprint.phone && (
                  <>
                    <br />
                    Phone:{' '}
                    <a href={`tel:${imprint.phone.replace(/[^+\d]/g, '')}`} className="privacy-link">
                      {imprint.phone}
                    </a>
                  </>
                )}
              </p>
            </section>

            {imprint.vatId && (
              <section className="privacy-section">
                <h2>VAT ID</h2>
                <p>{imprint.vatId}</p>
              </section>
            )}
          </>
        )}

        <div className="privacy-back">
          <a href="/" className="privacy-link">Back to Home</a>
        </div>
      </div>
    </main>
  )
}

export default Imprint
