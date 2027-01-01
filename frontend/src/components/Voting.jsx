import { useState, useEffect, useRef } from 'react'
import { FinalShowdown } from './EasterEgg'
import SpotifyPlayer from './SpotifyPlayer'

// Everything recordVote changes in localStorage
const VOTE_KEYS = ['lstMember', 'cmp1', 'cmp2', 'head1', 'head2', 'rec', 'nrec', 'equal', 'scores', 'votingIndex']

// Most votes that can still be needed. Merging two lists takes at most one vote
// less than they have songs together, and fewer once one list runs out, so the
// exact number is not known in advance. Lists are merged in pairs from the end.
function maxRemainingVotes(lstMember, { cmp1, cmp2, head1, head2 }) {
  let votes = lstMember[cmp1].length - head1 + (lstMember[cmp2].length - head2) - 1
  for (let i = cmp1 - 2; i > 0; i -= 2) {
    votes += lstMember[i].length + lstMember[i + 1].length - 1
  }
  return votes
}

function Voting({ tracks, onShowResults }) {
  const [votingIndex, setVotingIndex] = useState(0)
  // State before each vote, newest last. Kept in memory only, like the battle itself.
  const history = useRef([])

  useEffect(() => {
    const idx = parseInt(localStorage.getItem('votingIndex') || '0', 10)
    setVotingIndex(idx)
  }, [])

  const getNextPair = () => {
    const lstMember = JSON.parse(localStorage.getItem('lstMember') || '[]')
    const equal = JSON.parse(localStorage.getItem('equal') || '{}')
    let cmp1 = parseInt(localStorage.getItem('cmp1') || '-1', 10)
    let cmp2 = parseInt(localStorage.getItem('cmp2') || '-1', 10)
    let head1 = parseInt(localStorage.getItem('head1') || '0', 10)
    let head2 = parseInt(localStorage.getItem('head2') || '0', 10)
    let rec = JSON.parse(localStorage.getItem('rec') || '[]')
    let nrec = parseInt(localStorage.getItem('nrec') || '0', 10)

    if (cmp1 < 0 || cmp2 < 0) {
      return null // Voting finished
    }

    const aIdx = lstMember[cmp1]?.[head1]
    const bIdx = lstMember[cmp2]?.[head2]

    if (aIdx === undefined || bIdx === undefined) {
      return null
    }

    return { lstMember, aIdx, bIdx, head1, head2, cmp1, cmp2, rec, nrec, equal }
  }

  const recordVote = (winnerIdx) => {
    const lstMember = JSON.parse(localStorage.getItem('lstMember') || '[]')
    const parent = JSON.parse(localStorage.getItem('parent') || '[]')
    const scores = JSON.parse(localStorage.getItem('scores') || '{}')
    
    let cmp1 = parseInt(localStorage.getItem('cmp1') || '-1', 10)
    let cmp2 = parseInt(localStorage.getItem('cmp2') || '-1', 10)
    let head1 = parseInt(localStorage.getItem('head1') || '0', 10)
    let head2 = parseInt(localStorage.getItem('head2') || '0', 10)
    let rec = JSON.parse(localStorage.getItem('rec') || '[]')
    let nrec = parseInt(localStorage.getItem('nrec') || '0', 10)
    let equal = JSON.parse(localStorage.getItem('equal') || '{}')

    // Get current pair
    if (cmp1 < 0 || cmp2 < 0) {
      onShowResults()
      return
    }

    const aIdx = lstMember[cmp1]?.[head1]
    const bIdx = lstMember[cmp2]?.[head2]

    if (aIdx === undefined || bIdx === undefined) {
      onShowResults()
      return
    }

    history.current.push(VOTE_KEYS.map((key) => [key, localStorage.getItem(key)]))

    // Record score - winnerIdx can be: aIdx, bIdx, [aIdx, bIdx] (both), or null (no opinion)
    if (typeof winnerIdx === 'number') {
      // One track wins
      const trackId = tracks[winnerIdx].id
      scores[trackId] = (scores[trackId] || 0) + 1
    } else if (Array.isArray(winnerIdx)) {
      // Both equal - link them and give both points
      winnerIdx.forEach((idx) => {
        const trackId = tracks[idx].id
        scores[trackId] = (scores[trackId] || 0) + 1
      })
      equal[bIdx] = aIdx
    }
    // null = no opinion, skip scoring

    // Advance through the merge process
    if (Array.isArray(winnerIdx)) {
      // Both - add both tracks
      rec[nrec++] = aIdx
      rec[nrec++] = bIdx
      head1++
      head2++
    } else if (winnerIdx === aIdx) {
      // Left wins
      rec[nrec++] = aIdx
      head1++
    } else if (winnerIdx === bIdx) {
      // Right wins
      rec[nrec++] = bIdx
      head2++
    } else if (winnerIdx === null) {
      // No opinion - choose left by default but don't score
      rec[nrec++] = aIdx
      head1++
    }

    // Check if one list is exhausted
    const len1 = lstMember[cmp1]?.length || 0
    const len2 = lstMember[cmp2]?.length || 0

    if (head1 >= len1) {
      // List 1 exhausted, copy remaining from list 2 (no comparisons needed)
      while (head2 < len2) {
        rec[nrec++] = lstMember[cmp2][head2++]
      }
    } else if (head2 >= len2) {
      // List 2 exhausted, copy remaining from list 1 (no comparisons needed)
      while (head1 < len1) {
        rec[nrec++] = lstMember[cmp1][head1++]
      }
    }

    // Check if merge is complete (both lists exhausted)
    if (head1 >= len1 && head2 >= len2) {
      // Copy merged result back to parent
      const parentIdx = parent[cmp1]
      if (parentIdx >= 0) {
        lstMember[parentIdx] = [...rec]
      }

      // Remove the two merged lists
      lstMember.pop()
      lstMember.pop()
      
      // Move to next merge
      cmp1 -= 2
      cmp2 -= 2
      head1 = 0
      head2 = 0
      rec = []
      nrec = 0
    }

    localStorage.setItem('cmp1', String(cmp1))
    localStorage.setItem('cmp2', String(cmp2))
    localStorage.setItem('head1', String(head1))
    localStorage.setItem('head2', String(head2))
    localStorage.setItem('rec', JSON.stringify(rec))
    localStorage.setItem('nrec', String(nrec))
    localStorage.setItem('equal', JSON.stringify(equal))
    localStorage.setItem('scores', JSON.stringify(scores))
    localStorage.setItem('lstMember', JSON.stringify(lstMember))
    
    const newIdx = votingIndex + 1
    localStorage.setItem('votingIndex', String(newIdx))
    setVotingIndex(newIdx)

    if (cmp1 < 0) {
      onShowResults()
    }
  }

  const undoVote = () => {
    const previous = history.current.pop()
    if (!previous) return
    previous.forEach(([key, value]) => localStorage.setItem(key, value))
    setVotingIndex(parseInt(localStorage.getItem('votingIndex'), 10))
  }

  const state = getNextPair()

  // Vote with the left and right arrow keys
  useEffect(() => {
    if (!state) return
    const onKey = (e) => {
      if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
      // A held key must not vote again and again, and Alt+Left is "back" in browsers
      if (e.repeat || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
      if (e.target.closest?.('input, textarea, select')) return
      e.preventDefault()
      recordVote(e.key === 'ArrowLeft' ? state.aIdx : state.bIdx)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  // A click into a Spotify player moves the keyboard focus into its frame, where
  // the arrow keys never reach this page. Take it back, but only after a mouse
  // click, so the player stays usable for people who tab into it.
  useEffect(() => {
    // Browsers ignore blur() while they are still moving the focus, hence the timeout
    const onBlur = () => setTimeout(() => {
      const frame = document.activeElement
      if (frame?.matches('iframe.player:hover')) frame.blur()
    })
    window.addEventListener('blur', onBlur)
    return () => window.removeEventListener('blur', onBlur)
  }, [])

  if (!state) {
    return null
  }

  const maxVotes = votingIndex + maxRemainingVotes(state.lstMember, state)

  const a = tracks[state.aIdx]
  const b = tracks[state.bIdx]

  if (!a || !b) {
    return null
  }

  return (
    <div style={{ marginTop: '14px' }}>
      {tracks.length === 2 && <FinalShowdown />}
      <div className="voting">
        <div className="vote-card">
          <h3>{a.name}</h3>
          {a.artists && a.artists.length > 0 && (
            <p style={{ margin: '4px 0', opacity: 0.7, fontSize: '0.9em' }}>
              {a.artists.map(artist => artist.name).join(', ')}
            </p>
          )}
          {a.id && <SpotifyPlayer track={a} />}
          <div style={{ marginTop: '10px' }}>
            <button onClick={() => recordVote(state.aIdx)}>Choose left</button>
          </div>
        </div>

        <div className="center-controls">
          <button className="ghost" onClick={() => recordVote([state.aIdx, state.bIdx])}>
            Both
          </button>
          <button className="ghost" onClick={() => recordVote(null)}>
            No opinion
          </button>
        </div>

        <div className="vote-card">
          <h3>{b.name}</h3>
          {b.artists && b.artists.length > 0 && (
            <p style={{ margin: '4px 0', opacity: 0.7, fontSize: '0.9em' }}>
              {b.artists.map(artist => artist.name).join(', ')}
            </p>
          )}
          {b.id && <SpotifyPlayer track={b} />}
          <div style={{ marginTop: '10px' }}>
            <button onClick={() => recordVote(state.bIdx)}>Choose right</button>
          </div>
        </div>
      </div>

      <div className="progress">
        <span>
          Vote {votingIndex + 1} of {maxVotes > votingIndex + 1 ? 'up to ' : ''}{maxVotes}
        </span>
        <span className="key-hint">Use ← and → to vote</span>
        <button className="ghost" onClick={undoVote} disabled={votingIndex === 0}>
          Undo last vote
        </button>
      </div>
    </div>
  )
}

export default Voting
