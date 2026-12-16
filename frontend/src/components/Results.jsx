import { useState, useEffect } from 'react'

function Results({ tracks, albumName, shareUrl, album }) {
  const isPlaylist = album?.type === 'playlist'
  // Artist (albums) or owner (playlists) shown under the title
  const artistList = album?.artists?.length ? album.artists : tracks[0]?.album?.artists || []
  const albumArtist = artistList.map((a) => a.name).filter(Boolean).join(', ')
  const artist = isPlaylist
    ? (album?.owner?.display_name ? `Playlist by ${album.owner.display_name}` : '')
    : albumArtist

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

    // Get cover image URL
    const coverImage = album?.images?.[0]?.url || ''
    
    // Get album ID - prefer album.id, fallback to extracting from first track
    let albumId = album?.id
    if (!albumId && tracks.length > 0) {
      // Try to extract album ID from first track's album property
      albumId = tracks[0]?.album?.id
    }
    if (!albumId) {
      albumId = 'unknown'
    }

    try {
      const resp = await fetch('/api/generate-image', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({
          title: albumName,
          artist: artist,
          albumId: albumId,
          items: items,
          shareUrl: shareUrl || '',
          coverImage: coverImage
        })
      })
      
      if (resp.ok) {
        const data = await resp.json()
        if (data.url) {
          setUploadedUrl(data.url)
          setImageUrl(data.url)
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

  const handleCopyLink = async () => {
    let linkToCopy = imageUrl || shareUrl || window.location.href
    // Convert relative URL to absolute for sharing
    if (imageUrl && imageUrl.startsWith('/')) {
      linkToCopy = window.location.origin + imageUrl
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
          url: shareUrl || window.location.origin,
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

  const siteUrl = shareUrl || window.location.origin
  const shareText = `I ranked the songs in "${albumName}" by their awesomeness! 🎵`
  const enc = encodeURIComponent
  // Social intents can't attach files, so the ranking image goes in as a link
  const imageLink = imageUrl ? (imageUrl.startsWith('/') ? window.location.origin + imageUrl : imageUrl) : ''
  const textWithImage = imageLink ? `${shareText}\n${imageLink}` : shareText
  const socialLinks = [
    { name: 'WhatsApp', url: `https://wa.me/?text=${enc(`${textWithImage}\n${siteUrl}`)}` },
    { name: 'Telegram', url: `https://t.me/share/url?url=${enc(siteUrl)}&text=${enc(textWithImage)}` },
    { name: 'X / Twitter', url: `https://twitter.com/intent/tweet?text=${enc(textWithImage)}&url=${enc(siteUrl)}` },
    { name: 'Reddit', url: `https://www.reddit.com/submit?url=${enc(imageLink || siteUrl)}&title=${enc(shareText)}` },
    { name: 'LinkedIn', url: `https://www.linkedin.com/sharing/share-offsite/?url=${enc(siteUrl)}` },
    { name: 'Bluesky', url: `https://bsky.app/intent/compose?text=${enc(`${textWithImage}\n${siteUrl}`)}` },
    { name: 'Threads', url: `https://www.threads.net/intent/post?text=${enc(`${textWithImage}\n${siteUrl}`)}` },
    { name: 'E-Mail', url: `mailto:?subject=${enc('Songbattle Results')}&body=${enc(`${textWithImage}\n${siteUrl}`)}`, mail: true },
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
