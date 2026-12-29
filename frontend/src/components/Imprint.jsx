import { useState, useEffect } from 'react'

// The operator's details come from the server's environment variables
// (IMPRINT_*), never put them in the code.
function Imprint() {
  const [imprint, setImprint] = useState(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    // The server only answers with this header, to keep simple bots out
    fetch('/api/imprint', { headers: { 'X-Imprint-Request': '1' } })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(r.status))))
      .then(setImprint)
      .catch(() => setFailed(true))
  }, [])

  return (
    <main className="privacy-page">
      <div className="privacy-container">
        <h1>Impressum</h1>
        <p className="privacy-date">Legal notice</p>

        {failed && <p>The legal notice could not be loaded.</p>}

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
