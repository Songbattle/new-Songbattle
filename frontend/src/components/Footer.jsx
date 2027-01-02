import { useState, useEffect } from 'react'
import api from '../utils/api'
import { openAdSettings, useAds } from '../utils/ads'
import AdConsent from './AdConsent'
import Credits from './Credits'

function Footer({ askForAds = false }) {
  const { unit: adsOn } = useAds()
  const [version, setVersion] = useState(null)
  const [hasImprint, setHasImprint] = useState(false)
  const [showCredits, setShowCredits] = useState(false)

  useEffect(() => {
    loadVersion()
    api('/api/config').then((cfg) => setHasImprint(cfg?.imprint === true))
  }, [])

  const loadVersion = async () => {
    try {
      const data = await api('/api/version')
      if (data && data.commit) {
        setVersion(data)
      }
    } catch (e) {
      // Ignore version load errors
    }
  }

  const shortCommit = version?.commit?.substring(0, 7) || ''
  const versionDisplay = version?.tag ? `${version.tag} (${shortCommit})` : shortCommit

  return (
    <footer className="footer">
      <div className="footer-content">
        <div className="footer-links">
          <a href="/stats" className="footer-link">Statistics</a>
          <a href="/privacy" className="footer-link">Privacy Policy</a>
          <button className="footer-link" aria-haspopup="dialog" onClick={() => setShowCredits(true)}>Credits</button>
          {hasImprint && <a href="/imprint" className="footer-link">Imprint</a>}
          {adsOn && <button className="footer-link" onClick={openAdSettings}>Ad settings</button>}
        </div>
        <div className="footer-version">
          <span className="version-label">Version:</span>{' '}
          {version ? (
            <a 
              href={`https://github.com/Songbattle/new-Songbattle/commit/${version.commit}`}
              target="_blank"
              rel="noopener noreferrer"
              className="footer-link"
              title={version.date}
            >
              {versionDisplay}
            </a>
          ) : (
            <span className="footer-link">—</span>
          )}
        </div>
        <div className="footer-text">
          {new Date().getFullYear()} Songbattle
        </div>
        <div className="footer-disclaimer">
          This project is not affiliated with, endorsed by, or in any way officially connected with Spotify AB.
        </div>
      </div>
      <AdConsent ask={askForAds} />
      {showCredits && <Credits onClose={() => setShowCredits(false)} />}
    </footer>
  )
}

export default Footer
