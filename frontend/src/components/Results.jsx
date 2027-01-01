import { useState, useEffect } from 'react'
import SharePanel from './SharePanel'
import { OWN_LIMIT_ERROR, retryHint } from '../utils/api'

function Results({ tracks, albumName, shareUrl, album }) {
  // Album artist, used for the download/share file name
  const artistList = album?.artists?.length ? album.artists : tracks[0]?.album?.artists || []
  const albumArtist = artistList.map((a) => a.name).filter(Boolean).join(', ')

  // File name for download/share, e.g. "Aurora Vale - Midnight Echoes (Songbattle).png"
  const imageFileName = (() => {
    const base = [albumArtist, albumName || 'Ranking'].filter(Boolean).join(' - ')
    const safe = base
      .replace(/[\\/:*?"<>|\u0000-\u001f]+/g, ' ')
      .replace(/\s+/g, ' ')
      .trim()
      .slice(0, 120)
      .trim()
    return `${safe || 'Ranking'} (Songbattle).png`
  })()
  const [imageUrl, setImageUrl] = useState(null)
  const [pageUrl, setPageUrl] = useState(null)
  const [rankedItems, setRankedItems] = useState([])
  const [imageState, setImageState] = useState('loading') // loading | ready | failed
  const [limitedFor, setLimitedFor] = useState('') // how long to wait if there were too many images
  const [zoomed, setZoomed] = useState(false)

  // Close the enlarged image with Escape
  useEffect(() => {
    if (!zoomed) return
    const onKey = (e) => e.key === 'Escape' && setZoomed(false)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [zoomed])

  useEffect(() => {
    generateImage()
  }, [])

  const retryImage = () => {
    setLimitedFor('')
    setImageState('loading')
    generateImage()
  }

  const generateImage = async () => {
    // Once voting is done, the first list of the merge sort holds the indices of
    // all tracks in ranked order, including tracks that never won a battle.
    const lstMember = JSON.parse(localStorage.getItem('lstMember') || '[]')
    const ranked = (lstMember[0] || []).map((idx) => tracks[idx]).filter(Boolean)
    const items = ranked.map((t, i) => ({ rank: i + 1, name: t.name }))
    
    setRankedItems(items)

    // Only the album and the order of track IDs are sent. The server looks up
    // title, artist, cover and track names itself.
    const id = album?.id || tracks[0]?.album?.id || ''

    try {
      const resp = await fetch('/api/generate-image', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({
          id,
          trackIds: ranked.map((t) => t.id),
        })
      })

      if (resp.ok) {
        const data = await resp.json()
        if (data.url) {
          setImageUrl(data.url)
          if (data.page) setPageUrl(data.page)
          return
        }
      }
      if (resp.status === 429) {
        const body = await resp.json().catch(() => ({}))
        if (body.error === OWN_LIMIT_ERROR) setLimitedFor(retryHint(resp))
      }
      setImageState('failed')
    } catch (e) {
      console.error('Failed to generate image:', e)
      setImageState('failed')
    }
  }

  const pageLink = pageUrl ? window.location.origin + pageUrl : ''

  const shareText = `I ranked the songs in "${albumName}" by their awesomeness! 🎵`
  // Social intents can't attach files. The share page (/r/...) carries Open Graph
  // tags, so Bluesky, X, WhatsApp etc. show the ranking image as the link preview.
  // It must be the only link in the text: Bluesky builds the card from the first link.
  const imageLink = imageUrl ? (imageUrl.startsWith('/') ? window.location.origin + imageUrl : imageUrl) : ''
  const link = pageLink || imageLink || shareUrl || window.location.origin

  const textResults = (
    <ol className="results-list">
      {rankedItems.map((it) => (
        <li key={it.rank}>{it.name}</li>
      ))}
    </ol>
  )

  return (
    <div style={{ marginTop: '14px' }}>
      <div className="card results">
        <h3>Your ranking</h3>
        <div className="results-layout">
          {imageState !== 'failed' && (
            <div className={`result-image-wrap ${imageState === 'ready' ? 'ready' : ''}`}>
              {imageState === 'loading' && <div className="result-image-loading">Creating your ranking image…</div>}
              {imageUrl && (
                <button type="button" className="result-image-button" onClick={() => setZoomed(true)} title="Enlarge">
                  <img
                    className="result-image"
                    src={imageUrl}
                    alt={`My favorite ranking for ${albumName}: ${rankedItems.map((it) => `${it.rank}. ${it.name}`).join(', ')}`}
                    onLoad={() => setImageState('ready')}
                    onError={() => setImageState('failed')}
                  />
                </button>
              )}
            </div>
          )}
          {imageState === 'failed' && (
            <div>
              {limitedFor && (
                <div className="search-message" role="status">
                  Too many ranking images in a short time. You can create yours in {limitedFor}.
                  <button type="button" className="ghost" onClick={retryImage}>
                    Try again
                  </button>
                </div>
              )}
              {textResults}
            </div>
          )}

          {imageState !== 'loading' && (
            <SharePanel imageUrl={imageState === 'ready' ? imageUrl : null} imageFileName={imageFileName} shareText={shareText} link={link} />
          )}
        </div>

        {zoomed && imageUrl && (
          <div className="result-lightbox" role="dialog" aria-modal="true" onClick={() => setZoomed(false)}>
            <img src={imageUrl} alt="" />
            <button type="button" className="result-lightbox-close" aria-label="Close" onClick={() => setZoomed(false)}>
              ×
            </button>
          </div>
        )}
      </div>
    </div>
  )
}

export default Results
