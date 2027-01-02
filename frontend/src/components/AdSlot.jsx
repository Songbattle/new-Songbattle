import { useEffect, useRef, useState } from 'react'
import { requestAd, useAds } from '../utils/ads'

// One Google ad, only for visitors who accepted ads
function AdSlot() {
  const { unit, accepted } = useAds()
  if (!unit || accepted !== true) return null
  return <Ad unit={unit} />
}

function Ad({ unit }) {
  const requested = useRef(false)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (requested.current) return // one request per element, also in StrictMode
    requested.current = true
    requestAd(unit.client, () => setFailed(true))
  }, [unit])

  if (failed) return null
  return (
    <aside className="ad-slot" aria-label="Advertisement">
      <div className="ad-label">Advertisement</div>
      <ins
        className="adsbygoogle"
        data-ad-client={unit.client}
        data-ad-slot={unit.slot}
        data-ad-format="horizontal"
        data-full-width-responsive="false"
      />
    </aside>
  )
}

export default AdSlot
