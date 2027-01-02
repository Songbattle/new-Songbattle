import { useEffect, useRef } from 'react'
import { answerAds, closeAdSettings, useAds } from '../utils/ads'

// Asks whether ads may be loaded. Only the start page asks on its own (ask):
// it is the only page with an ad, and the question must not cover the Spotify
// players in a battle. Elsewhere it opens from the footer.
function AdConsent({ ask }) {
  const { unit, accepted, settingsOpen } = useAds()
  const ref = useRef(null)

  // Opened from the footer: take keyboard users to the question
  useEffect(() => {
    if (settingsOpen) ref.current?.focus()
  }, [settingsOpen])

  if (!unit || !(settingsOpen || (ask && accepted === null))) return null

  return (
    <section ref={ref} className="ad-consent" aria-labelledby="ad-consent-title" tabIndex={-1}>
      <h2 id="ad-consent-title">Is one ad okay?</h2>
      <p>
        If you accept, Google shows an ad below the search. For this, Google and its{' '}
        <a href="https://support.google.com/adsense/answer/9012903" target="_blank" rel="noopener noreferrer">ad partners</a>{' '}
        store and read cookies on your device and receive data such as your IP address, to limit how often you see an
        ad, to measure ads, and to prevent fraud. The ads are not personalized. If you decline, there are no ads and
        everything else works the same. You can change your mind at any time under "Ad settings" at the bottom of the
        page. <a href="/privacy#ads" target="_blank" rel="noopener noreferrer">Privacy Policy</a>
      </p>
      {accepted !== null && <p>Your current choice: {accepted ? 'ads accepted. Choosing "No ads" reloads the page' : 'no ads'}.</p>}
      <div className="ad-consent-actions">
        {/* Same look on purpose: declining must be as easy as accepting */}
        <button type="button" onClick={() => answerAds(false)}>No ads</button>
        <button type="button" onClick={() => answerAds(true)}>Accept ads</button>
        {settingsOpen && accepted !== null && (
          <button type="button" className="ghost" onClick={closeAdSettings}>Close</button>
        )}
      </div>
    </section>
  )
}

export default AdConsent
