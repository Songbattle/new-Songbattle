import { useState, useEffect, useRef } from 'react'
import api, { RATE_LIMITED } from './utils/api'
import { albumHash, decodeRanking, parseAlbumHash } from './utils/ranking'
import Header from './components/Header'
import SearchPanel from './components/SearchPanel'
import AlbumView from './components/AlbumView'
import Voting from './components/Voting'
import Results from './components/Results'
import { Comparison, CompareInvite, FriendNotice } from './components/Comparison'
import Sidebar from './components/Sidebar'
import Footer from './components/Footer'
import Hero from './components/Hero'
import AlbumBanner from './components/AlbumBanner'
import DailyBattle from './components/DailyBattle'
import Privacy from './components/Privacy'
import Admin from './components/Admin'
import Stats from './components/Stats'
import Imprint from './components/Imprint'

// Efficient merge-sort based voting - only necessary comparisons
function generateVotingPairs(tracks) {
  if (tracks.length < 2) return []

  const n = tracks.length
  // For merge sort: O(n log n) comparisons
  // Empirically: around 1.5 * n * log2(n) comparisons
  const estimatedBattles = Math.ceil(n * Math.log2(n) * 1.5)
  
  const pairs = []
  const used = new Set()

  // Generate random unique pairs until we reach estimated battles
  while (pairs.length < estimatedBattles && pairs.length < n * n) {
    const i = Math.floor(Math.random() * n)
    const j = Math.floor(Math.random() * n)
    
    if (i !== j) {
      const key = i < j ? `${i},${j}` : `${j},${i}`
      if (!used.has(key)) {
        used.add(key)
        pairs.push([tracks[i], tracks[j]])
      }
    }
  }

  // Shuffle for better UX
  for (let i = pairs.length - 1; i > 0; i--) {
    const k = Math.floor(Math.random() * (i + 1))
    ;[pairs[i], pairs[k]] = [pairs[k], pairs[i]]
  }

  return pairs
}

function App() {
  const [shareUrl, setShareUrl] = useState('')
  const [currentAlbum, setCurrentAlbum] = useState(null)
  const [tracks, setTracks] = useState([])
  const [votingActive, setVotingActive] = useState(false)
  const [resultsActive, setResultsActive] = useState(false)
  const [friendCode, setFriendCode] = useState(null) // a friend's ranking from the link
  const [myOrder, setMyOrder] = useState(null) // own finished ranking, as track positions
  const [showPrivacy, setShowPrivacy] = useState(false)
  const [tokenStatus, setTokenStatus] = useState(null) // null: not known yet
  const [loginInfo, setLoginInfo] = useState(null)
  const currentRef = useRef(null)

  useEffect(() => {
    loadConfig()
    loadTokenStatus()
    checkLoginResponse()
    
    // Listen for rate limit events
    const handleRateLimit = (event) => {
      setLoginInfo({ type: 'warning', message: event.detail.message })
      setTimeout(() => setLoginInfo(null), 10000)
    }
    window.addEventListener('api-rate-limit', handleRateLimit)
    
    // Check URL for privacy page
    if (window.location.pathname === '/privacy') {
      setShowPrivacy(true)
    }

    // Open a shared album from the URL hash (#album=ID), maybe with a friend's ranking
    loadFromHash()

    // Handle browser navigation
    const handlePopState = () => {
      setShowPrivacy(window.location.pathname === '/privacy')
    }
    window.addEventListener('popstate', handlePopState)
    window.addEventListener('hashchange', loadFromHash)
    return () => {
      window.removeEventListener('popstate', handlePopState)
      window.removeEventListener('hashchange', loadFromHash)
      window.removeEventListener('api-rate-limit', handleRateLimit)
    }
  }, [])

  // Update URL when privacy state changes
  useEffect(() => {
    if (showPrivacy && window.location.pathname !== '/privacy') {
      window.history.pushState({}, '', '/privacy')
    } else if (!showPrivacy && window.location.pathname === '/privacy') {
      window.history.pushState({}, '', '/')
    }
  }, [showPrivacy])

  const loadConfig = async () => {
    try {
      const cfg = await api('/api/config')
      if (cfg && cfg.share_url) setShareUrl(cfg.share_url)
    } catch (e) {
      /* ignore */
    }
  }

  const loadTokenStatus = async () => {
    try {
      const status = await api('/api/token-status')
      setTokenStatus(Boolean(status && status.hasToken))
    } catch (e) {
      setTokenStatus(false)
    }
  }

  const checkLoginResponse = () => {
    const params = new URLSearchParams(window.location.search)
    if (params.get('admin') === 'success') {
      setLoginInfo({ type: 'success', message: 'Login successful! Token has been acquired.' })
      // Clear URL parameter
      window.history.replaceState({}, '', window.location.pathname)
      // Clear message after 5 seconds
      setTimeout(() => setLoginInfo(null), 5000)
      // Reload token status
      loadTokenStatus()
    } else if (params.get('login-info')) {
      setLoginInfo({ type: 'info', message: params.get('login-info') })
      // Clear URL parameter
      window.history.replaceState({}, '', window.location.pathname)
      // Clear message after 8 seconds
      setTimeout(() => setLoginInfo(null), 8000)
      // Reload token status
      loadTokenStatus()
    }
  }

  const loadFromHash = async () => {
    const link = parseAlbumHash(window.location.hash)
    if (!link) return
    const { id } = link
    // The open album only needs reloading if the link brings its own ranking.
    // Otherwise keep the battle or result and just compare with the friend.
    if (currentRef.current === id && !link.you) {
      setFriendCode(link.vs || null)
      return
    }
    const meta = await api(`/api/albums/${id}`)
    if (meta?.error === RATE_LIMITED) return // the message is already shown
    if (!meta || meta.error || !meta.id) {
      setLoginInfo({ type: 'warning', message: 'Could not load the shared album.' })
      setTimeout(() => setLoginInfo(null), 8000)
      return
    }
    handleSelectAlbum(meta, link)
  }

  const handleSelectAlbum = async (album, link = {}) => {
    currentRef.current = album.id
    const hash = albumHash(album.id, link)
    if (window.location.hash !== hash) {
      window.history.replaceState({}, '', window.location.pathname + hash)
    }
    setCurrentAlbum(album)
    const res = await api(`/api/albums/${album.id}/tracks`)
    if (res.error === RATE_LIMITED) {
      // Back to the start page, which shows why the album can't be opened now
      if (currentRef.current === album.id) handleBackToSearch()
      return
    }
    const trackList = (res.items || []).filter((t) => t && t.id && t.name)
    
    setTracks(trackList)
    setFriendCode(link.vs || null)
    setVotingActive(false)
    setResultsActive(false)

    // The link already holds both rankings: show the comparison, no battle
    const linkedOrder = decodeRanking(link.vs, trackList.length) && decodeRanking(link.you, trackList.length)
    setMyOrder(linkedOrder)
    if (linkedOrder) return

    // Auto-start voting if enough tracks
    if (trackList.length >= 2) {
      setTimeout(() => {
        startVotingWithTracks(trackList)
      }, 100)
    }
  }

  const startVotingWithTracks = (trackList) => {
    if (trackList.length < 2) return
    
    // Use the old efficient merge-sort algorithm with equal-linking
    const lstMember = []
    const parent = []
    let n = 0

    // Initialize with all track indices
    lstMember[n] = trackList.map((_, i) => i)
    parent[n] = -1
    n++

    // Recursively divide into pairs (like merge sort)
    for (let i = 0; i < lstMember.length; i++) {
      if (lstMember[i].length >= 2) {
        const mid = Math.ceil(lstMember[i].length / 2)
        lstMember[n] = lstMember[i].slice(0, mid)
        parent[n] = i
        n++
        lstMember[n] = lstMember[i].slice(mid, lstMember[i].length)
        parent[n] = i
        n++
      }
    }

    // Store the sorting structure for voting
    localStorage.setItem('lstMember', JSON.stringify(lstMember))
    localStorage.setItem('parent', JSON.stringify(parent))
    localStorage.setItem('cmp1', String(lstMember.length - 2))
    localStorage.setItem('cmp2', String(lstMember.length - 1))
    localStorage.setItem('head1', '0')
    localStorage.setItem('head2', '0')
    
    // Initialize equal array (for linking equal items)
    const equal = {}
    for (let i = 0; i < trackList.length; i++) {
      equal[i] = -1
    }
    localStorage.setItem('equal', JSON.stringify(equal))
    localStorage.setItem('rec', JSON.stringify([]))
    localStorage.setItem('nrec', '0')
    localStorage.setItem('votingIndex', '0')
    localStorage.setItem('scores', JSON.stringify({}))
    localStorage.removeItem('isPlaylistBattle') // left over from the removed playlist mode
    
    setMyOrder(null)
    setVotingActive(true)
    setResultsActive(false)
  }

  const handleStartVoting = () => {
    window.history.replaceState({}, '', window.location.pathname + albumHash(currentAlbum.id, { vs: friendCode }))
    startVotingWithTracks(tracks)
  }

  const handleShowResults = () => {
    // After the last vote, the first list holds all track positions in ranked order
    setMyOrder(JSON.parse(localStorage.getItem('lstMember') || '[]')[0] || null)
    setVotingActive(false)
    setResultsActive(true)
  }

  const handleBackToSearch = () => {
    currentRef.current = null
    window.history.replaceState({}, '', window.location.pathname + window.location.search)
    setCurrentAlbum(null)
    setFriendCode(null)
    setMyOrder(null)
    setTracks([])
    setVotingActive(false)
    setResultsActive(false)
  }

  // Admin area (Discord login, Spotify token management)
  if (window.location.pathname === '/admin') {
    return (
      <div className="full-page">
        <Admin />
        <Footer />
      </div>
    )
  }

  // Public battle statistics
  if (window.location.pathname === '/stats') {
    return (
      <div className="full-page">
        <Stats />
        <Footer />
      </div>
    )
  }

  // Legal notice of the operator
  if (window.location.pathname === '/imprint') {
    return (
      <div className="full-page">
        <Imprint />
        <Footer />
      </div>
    )
  }

  // Show privacy page
  if (showPrivacy) {
    return (
      <div className="full-page">
        <Privacy />
        <Footer />
      </div>
    )
  }

  const friendOrder = decodeRanking(friendCode, tracks.length)

  return (
    <div className={currentAlbum ? 'album-mode' : ''}>
      <div className="container">
        <Header tokenStatus={tokenStatus} />

        <main className="centered-content">
          <div>
            {!currentAlbum && <Hero />}
            {!currentAlbum && tokenStatus !== false && <AlbumBanner onSelect={handleSelectAlbum} />}
            {!currentAlbum && tokenStatus !== false && <DailyBattle onSelectAlbum={handleSelectAlbum} />}
            {!currentAlbum && <SearchPanel onSelectAlbum={handleSelectAlbum} tokenStatus={tokenStatus} showIntro={!currentAlbum} loginInfo={loginInfo} />}

            {currentAlbum && (
              <AlbumView
                album={currentAlbum}
                tracks={tracks}
                onBack={handleBackToSearch}
                votingActive={votingActive}
              />
            )}

            {friendCode && tracks.length >= 2 && (votingActive || !friendOrder) && (
              <FriendNotice valid={Boolean(friendOrder)} />
            )}

            {votingActive && (
              <Voting tracks={tracks} onShowResults={handleShowResults} />
            )}

            {resultsActive && (
              <Results
                tracks={tracks}
                albumName={currentAlbum?.name || 'Results'}
                shareUrl={shareUrl}
                album={currentAlbum}
              />
            )}

            {friendOrder && myOrder && (
              <Comparison
                album={currentAlbum}
                tracks={tracks}
                mine={myOrder}
                theirs={friendOrder}
                onRank={resultsActive ? undefined : handleStartVoting}
              />
            )}

            {resultsActive && myOrder && <CompareInvite album={currentAlbum} order={myOrder} />}
          </div>

          {!currentAlbum && <Sidebar />}
        </main>
      </div>
      
      <Footer />
    </div>
  )
}

export default App
