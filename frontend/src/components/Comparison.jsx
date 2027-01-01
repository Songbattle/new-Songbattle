import { useState } from 'react'
import { albumHash, compareRankings, encodeRanking } from '../utils/ranking'

function LinkButton({ hash, title, className, children }) {
  const [copied, setCopied] = useState(false)

  const share = async () => {
    const url = `${window.location.origin}/${hash}`
    try {
      if (navigator.share && /Mobi|Android/i.test(navigator.userAgent)) {
        await navigator.share({ title, url })
        return
      }
      await navigator.clipboard.writeText(url)
    } catch (e) {
      // Closing the share menu is not an error
      if (e.name !== 'AbortError') window.prompt('Copy this link:', url)
      return
    }
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <button type="button" className={className} onClick={share}>
      {copied ? 'Link copied!' : children}
    </button>
  )
}

// Shown during the battle when the album was opened from a friend's link.
export function FriendNotice({ valid }) {
  return (
    <div className="card compare-notice" role="status">
      {valid
        ? 'A friend has already ranked this album. Finish your battle to see how well you match. No spoilers until then!'
        : "Your friend's ranking in this link can't be read, so there is no comparison. You can still rank the album yourself."}
    </div>
  )
}

// Shown below a finished ranking: a link with the ranking for a friend.
export function CompareInvite({ album, order }) {
  return (
    <div className="card compare">
      <h3>Compare with a friend</h3>
      <p>
        Send this link to a friend. Once they have ranked the album too, they see where you
        agree. The link itself holds your ranking, so the comparison needs no account.
      </p>
      <LinkButton
        hash={albumHash(album.id, { vs: encodeRanking(order) })}
        title={`Songbattle: ${album.name}`}
      >
        Copy comparison link
      </LinkButton>
    </div>
  )
}

function verdict(percent) {
  if (percent === 100) return 'Exactly the same ranking!'
  if (percent >= 80) return 'You two are musical soulmates.'
  if (percent >= 60) return 'You have a lot in common.'
  if (percent >= 40) return 'You agree on some, argue about the rest.'
  return 'Your tastes could hardly be more different.'
}

// Compares two rankings (track positions from first to last place). `onRank` is
// set when the link already held both rankings, so no battle has been played.
export function Comparison({ album, tracks, mine, theirs, onRank }) {
  const { rows, percent, topSize, sharedTop, biggestDifference } = compareRankings(mine, theirs)
  const names = sharedTop.map((r) => tracks[r.track].name).join(', ')

  return (
    <div className="card compare">
      <h3>You and your friend</h3>
      <div className="compare-score">
        <strong>{percent}%</strong>
        <div>
          <div>{verdict(percent)}</div>
          <small>You put {percent}% of all song pairs in the same order.</small>
        </div>
      </div>

      <p>
        {sharedTop.length > 0
          ? <>In both your top {topSize}: <strong>{names}</strong></>
          : `No song made it into both your top ${topSize}.`}
      </p>
      {biggestDifference && (
        <p>
          Biggest disagreement: <strong>{tracks[biggestDifference.track].name}</strong> (you #
          {biggestDifference.mine}, friend #{biggestDifference.theirs})
        </p>
      )}

      <table className="compare-table">
        <thead>
          <tr>
            <th scope="col">Song</th>
            <th scope="col">You</th>
            <th scope="col">Friend</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.track} className={r.diff === 0 ? 'same' : undefined}>
              <td>{tracks[r.track].name}</td>
              <td>{r.mine}</td>
              <td>
                {r.theirs}
                {r.diff === 0 && <span role="img" aria-label="same place"> ✓</span>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>

      {onRank ? (
        <button type="button" className="ghost" onClick={onRank}>
          Rank it again
        </button>
      ) : (
        <LinkButton
          hash={albumHash(album.id, { vs: encodeRanking(mine), you: encodeRanking(theirs) })}
          title={`Songbattle: ${album.name}`}
        >
          Copy result link for your friend
        </LinkButton>
      )}
    </div>
  )
}
