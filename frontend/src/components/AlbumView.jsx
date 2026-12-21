import { useState } from 'react'
import { LoneChampion } from './EasterEgg'

function AlbumView({ album, tracks, onBack, votingActive }) {
  const [showTracks, setShowTracks] = useState(false)
  const [copied, setCopied] = useState(false)

  const copyLink = async () => {
    const url = `${window.location.origin}/#album=${album.id}`
    try {
      if (navigator.share && /Mobi|Android/i.test(navigator.userAgent)) {
        await navigator.share({ title: `Songbattle: ${album.name}`, url })
        return
      }
      await navigator.clipboard.writeText(url)
    } catch (e) {
      window.prompt('Copy this link:', url)
      return
    }
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  const coverImage = album.images?.[0]?.url || `https://picsum.photos/seed/${album.id}/64`

  return (
    <div>
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          gap: '12px'
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: '12px', minWidth: 0 }}>
          <img 
            src={coverImage} 
            alt={album.name}
            style={{
              width: '48px',
              height: '48px',
              borderRadius: '4px',
              objectFit: 'cover',
              flexShrink: 0
            }}
          />
          <h2 style={{ margin: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{album.name}</h2>
        </div>
        <div style={{ display: 'flex', gap: '8px' }}>
          <button className="ghost" onClick={copyLink}>
            {copied ? 'Link copied!' : 'Share'}
          </button>
          <button className="ghost" onClick={onBack}>
            Back to Search
          </button>
        </div>
      </div>

      <div className="card tracks" style={{ marginTop: '14px' }}>
        <div>{tracks.length} {tracks.length === 1 ? 'Track' : 'Tracks'}</div>
        <div style={{ marginTop: '8px' }}>
          <button
            className="ghost"
            onClick={() => setShowTracks(!showTracks)}
          >
            {showTracks ? 'Hide tracks' : 'Show tracks'}
          </button>
        </div>
        {showTracks && (
          <div style={{ marginTop: '8px' }}>
            {tracks.map((t) => (
              <div key={t.id} className="track">
                {t.name}
              </div>
            ))}
          </div>
        )}
      </div>

      {tracks.length === 1 && <LoneChampion track={tracks[0]} />}
    </div>
  )
}

export default AlbumView
