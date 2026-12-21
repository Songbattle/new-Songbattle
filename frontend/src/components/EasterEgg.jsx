import { useState } from 'react'

const CONFETTI = ['🎉', '👑', '✨', '🏆', '🎶', '⭐']

// Shown instead of a battle when an album has only one track: the lone song
// wins by default. Clicking the trophy fires another confetti round.
export function LoneChampion({ track }) {
  const [round, setRound] = useState(0)
  const artists = track.artists?.map((a) => a.name).join(', ')

  return (
    <div className="card easter-egg" style={{ marginTop: '14px' }}>
      <div className="easter-confetti" key={round} aria-hidden="true">
        {Array.from({ length: 18 }, (_, i) => (
          <span
            key={i}
            style={{
              left: `${(i * 37) % 100}%`,
              animationDelay: `${(i % 6) * 0.12}s`,
              animationDuration: `${1.6 + (i % 4) * 0.3}s`
            }}
          >
            {CONFETTI[i % CONFETTI.length]}
          </span>
        ))}
      </div>

      <button
        className="easter-trophy"
        onClick={() => setRound((r) => r + 1)}
        title="Celebrate again"
        aria-label="Celebrate again"
      >
        🏆
      </button>
      <h3 style={{ margin: '6px 0 4px' }}>Undefeated champion!</h3>
      <p style={{ margin: 0 }}>
        <strong>{track.name}</strong>
        {artists && <span style={{ color: 'var(--muted)' }}> by {artists}</span>}
      </p>
      <p style={{ margin: '8px 0 0', color: 'var(--muted)' }}>
        Wins by default. No other song dared to show up.
      </p>
      <div className="easter-podium" aria-hidden="true">
        <div className="easter-step second">2<small>nobody</small></div>
        <div className="easter-step first">1<small>this song</small></div>
        <div className="easter-step third">3<small>also nobody</small></div>
      </div>
      {track.id && (
        <iframe
          title={track.name}
          src={`https://open.spotify.com/embed/track/${track.id}?utm_source=generator&theme=0`}
          width="100%"
          height="80"
          allow="autoplay; clipboard-write; encrypted-media; fullscreen; picture-in-picture"
          loading="lazy"
          style={{ marginTop: '12px', borderRadius: '8px', border: 0 }}
        ></iframe>
      )}
    </div>
  )
}

// Banner above the battle when an album has exactly two tracks.
export function FinalShowdown() {
  return (
    <div className="card easter-showdown">
      <span className="easter-glove left" aria-hidden="true">🥊</span>
      <div>
        <strong>Final showdown!</strong>
        <div style={{ color: 'var(--muted)', fontSize: '0.9em' }}>
          Only two songs, so this one battle decides everything. No pressure.
        </div>
      </div>
      <span className="easter-glove right" aria-hidden="true">🥊</span>
    </div>
  )
}
