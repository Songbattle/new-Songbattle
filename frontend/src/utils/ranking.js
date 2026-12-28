// A finished ranking as a short text that fits in a link. It lists the songs
// from first to last place by their position in the album (0-based, in the order
// of /api/albums/{id}/tracks): one base64url character per song, or two for
// albums with more than 64 songs. "CADB" means: third track first, then the
// first, the fourth and the second one.
const ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_'
const BASE = ALPHABET.length

const charsPerSong = (count) => (count > BASE ? 2 : 1)

export function encodeRanking(order) {
  const wide = charsPerSong(order.length) === 2
  return order
    .map((i) => (wide ? ALPHABET[Math.floor(i / BASE)] : '') + ALPHABET[i % BASE])
    .join('')
}

// Returns the ranked track positions, or null unless the code ranks each of the
// album's `count` songs exactly once.
export function decodeRanking(code, count) {
  const width = charsPerSong(count)
  if (!code || code.length !== count * width) return null
  const order = []
  for (let c = 0; c < code.length; c += width) {
    let index = 0
    for (const char of code.slice(c, c + width)) {
      const value = ALPHABET.indexOf(char)
      if (value < 0) return null
      index = index * BASE + value
    }
    if (index >= count) return null
    order.push(index)
  }
  return new Set(order).size === count ? order : null
}

// Album links: #album=ID, optionally with a friend's ranking to compare with
// (vs), and with the ranking of the person opening the link (you) when a friend
// sends the finished comparison back. The part after # never reaches the server.
export function parseAlbumHash(hash) {
  const m = hash.match(/^#album=([A-Za-z0-9]+)(?:&vs=([\w-]+)(?:&you=([\w-]+))?)?$/i)
  return m && { id: m[1], vs: m[2], you: m[3] }
}

export function albumHash(id, { vs, you } = {}) {
  return `#album=${id}${vs ? `&vs=${vs}` : ''}${vs && you ? `&you=${you}` : ''}`
}

// Compares two rankings of the same songs.
export function compareRankings(mine, theirs) {
  const theirRank = new Map(theirs.map((track, i) => [track, i + 1]))
  const rows = mine.map((track, i) => ({
    track,
    mine: i + 1,
    theirs: theirRank.get(track),
    diff: Math.abs(i + 1 - theirRank.get(track)),
  }))

  // Share of all song pairs that both people put in the same order
  let pairs = 0
  let agreed = 0
  for (let a = 0; a < rows.length; a++) {
    for (let b = a + 1; b < rows.length; b++) {
      pairs++
      if (rows[a].theirs < rows[b].theirs) agreed++
    }
  }

  const topSize = Math.min(3, Math.floor(rows.length / 2))
  const furthest = rows.reduce((max, row) => (row.diff > max.diff ? row : max))
  return {
    rows,
    // Rounded down, so 100 always means identical rankings
    percent: Math.floor((agreed / pairs) * 100),
    topSize,
    sharedTop: rows.filter((r) => r.mine <= topSize && r.theirs <= topSize),
    // Neighbours swapping places is not a disagreement worth mentioning
    biggestDifference: furthest.diff > 1 ? furthest : null,
  }
}
