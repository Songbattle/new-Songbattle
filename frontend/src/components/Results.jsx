import { useState, useEffect } from 'react'

function Results({ tracks, albumName, shareUrl, album }) {
  const isPlaylist = album?.type === 'playlist'
  // Album artist, used for the download/share file name
  const artistList = album?.artists?.length ? album.artists : tracks[0]?.album?.artists || []
  const albumArtist = artistList.map((a) => a.name).filter(Boolean).join(', ')

  // File name for download/share, e.g. "Aurora Vale - Midnight Echoes (Songbattle).png"
  const imageFileName = (() => {
    const base = [isPlaylist ? '' : albumArtist, albumName || 'Ranking'].filter(Boolean).join(' - ')
    const safe = base
      .replace(/[\\/:*?"<>|\u0000-\u001f]+/g, ' ')
      .replace(/\s+/g, ' ')
      .trim()
      .slice(0, 120)
      .trim()
    return `${safe || 'Ranking'} (Songbattle).png`
  })()
  const [imageUrl, setImageUrl] = useState(null)
  const [uploadedUrl, setUploadedUrl] = useState(null)
  const [pageUrl, setPageUrl] = useState(null)
  const [rankedItems, setRankedItems] = useState([])
  const [imageState, setImageState] = useState('loading') // loading | ready | failed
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

  const generateImage = async () => {
    const scores = JSON.parse(localStorage.getItem('scores') || '{}')
    const ranked = Object.entries(scores).sort((a, b) => b[1] - a[1])
    const items = ranked.map(([id, sc], i) => {
      const t = tracks.find((tt) => tt.id === id)
      return { rank: i + 1, name: t ? t.name : id, score: sc }
    })
    
    setRankedItems(items)

    // Only the album/playlist and the order of track IDs are sent. The server
    // looks up title, artist, cover and track names itself.
    const type = isPlaylist ? 'playlist' : 'album'
    const id = album?.id || tracks[0]?.album?.id || ''

    try {
      const resp = await fetch('/api/generate-image', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({
          type,
          id,
          trackIds: ranked.map(([trackId]) => trackId),
        })
      })

      if (resp.ok) {
        const data = await resp.json()
        if (data.url) {
          setUploadedUrl(data.url)
          setImageUrl(data.url)
          if (data.page) setPageUrl(data.page)
          return
        }
      }
      setImageState('failed')
    } catch (e) {
      console.error('Failed to generate image:', e)
      setImageState('failed')
    }
  }

  const handleOpenImage = () => {
    if (imageUrl) window.open(imageUrl, '_blank')
  }

  const handleDownloadImage = () => {
    if (!imageUrl) return
    const a = document.createElement('a')
    a.href = imageUrl
    a.download = imageFileName
    document.body.appendChild(a)
    a.click()
    a.remove()
  }

  const pageLink = pageUrl ? window.location.origin + pageUrl : ''

  const handleCopyLink = async () => {
    let linkToCopy = pageLink || imageUrl || shareUrl || window.location.href
    // Convert relative URL to absolute for sharing
    if (linkToCopy.startsWith('/')) {
      linkToCopy = window.location.origin + linkToCopy
    }
    try {
      await navigator.clipboard.writeText(linkToCopy)
      alert('Link copied to clipboard')
    } catch (e) {
      alert('Copy failed')
    }
  }

  const handleWebShare = async () => {
    if (navigator.share) {
      let shareFile = null
      let shareText = `I ranked the songs in "${albumName}" by their awesomeness! 🎵`
      
      // Try to use the generated image if available
      try {
        if (uploadedUrl && uploadedUrl.startsWith('/')) {
          // Try to fetch and share the image file
          const imgResponse = await fetch(window.location.origin + uploadedUrl)
          if (imgResponse.ok) {
            const blob = await imgResponse.blob()
            shareFile = new File([blob], imageFileName, { type: 'image/png' })
          }
        }
      } catch (e) {
        console.log('Could not fetch image for sharing')
      }

      try {
        const shareData = {
          title: 'Songbattle Results',
          text: shareText,
          url: pageLink || shareUrl || window.location.origin,
        }
        
        // Add image if we managed to fetch it
        if (shareFile && navigator.canShare && navigator.canShare({ files: [shareFile] })) {
          shareData.files = [shareFile]
        }
        
        await navigator.share(shareData)
      } catch (e) {
        if (e.name !== 'AbortError') {
          alert('Share failed')
        }
      }
    } else {
      alert('Web Share not supported in this browser')
    }
  }



  const openShareWindow = (url) => {
    window.open(url, '_blank', 'noopener,noreferrer,width=640,height=560')
  }

  const shareText = `I ranked the songs in "${albumName}" by their awesomeness! 🎵`
  const enc = encodeURIComponent
  // Social intents can't attach files. The share page (/s/...) carries Open Graph
  // tags, so Bluesky, X, WhatsApp etc. show the ranking image as the link preview.
  // It must be the only link in the text: Bluesky builds the card from the first link.
  const imageLink = imageUrl ? (imageUrl.startsWith('/') ? window.location.origin + imageUrl : imageUrl) : ''
  const link = pageLink || imageLink || shareUrl || window.location.origin
  const textWithLink = `${shareText}\n${link}`
  const socialLinks = [
    { name: 'WhatsApp', url: `https://wa.me/?text=${enc(textWithLink)}` },
    { name: 'Telegram', url: `https://t.me/share/url?url=${enc(link)}&text=${enc(shareText)}` },
    { name: 'X / Twitter', url: `https://twitter.com/intent/tweet?text=${enc(shareText)}&url=${enc(link)}` },
    { name: 'Reddit', url: `https://www.reddit.com/submit?url=${enc(link)}&title=${enc(shareText)}` },
    { name: 'LinkedIn', url: `https://www.linkedin.com/sharing/share-offsite/?url=${enc(link)}` },
    { name: 'Bluesky', url: `https://bsky.app/intent/compose?text=${enc(textWithLink)}` },
    { name: 'Threads', url: `https://www.threads.net/intent/post?text=${enc(textWithLink)}` },
    { name: 'E-Mail', url: `mailto:?subject=${enc('Songbattle Results')}&body=${enc(textWithLink)}`, mail: true },
  ]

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
        {imageState === 'failed' && textResults}

        {zoomed && imageUrl && (
          <div className="result-lightbox" role="dialog" aria-modal="true" onClick={() => setZoomed(false)}>
            <img src={imageUrl} alt="" />
            <button type="button" className="result-lightbox-close" aria-label="Close" onClick={() => setZoomed(false)}>
              ×
            </button>
          </div>
        )}

        <div className="share-area">
          {imageUrl && (
            <>
              <button className="ghost" onClick={handleDownloadImage}>
                Download image
              </button>
              <button className="ghost" onClick={handleOpenImage}>
                Open image
              </button>
            </>
          )}
          <button className="ghost" onClick={handleCopyLink}>
            Copy link
          </button>
          <button className="ghost" onClick={handleWebShare}>
            Share with image
          </button>
        </div>
        <div className="share-area">
          {socialLinks.map((s) => (
            <button
              key={s.name}
              className="ghost"
              onClick={() => (s.mail ? (window.location.href = s.url) : openShareWindow(s.url))}
            >
              {s.name}
            </button>
          ))}
        </div>
      </div>
    </div>
  )
}

export default Results
