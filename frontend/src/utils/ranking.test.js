import test from 'node:test'
import assert from 'node:assert/strict'
import { albumHash, compareRankings, decodeRanking, encodeRanking, parseAlbumHash } from './ranking.js'

const range = (n) => Array.from({ length: n }, (_, i) => i)

test('encodes positions in album order', () => {
  assert.equal(encodeRanking([2, 0, 3, 1]), 'CADB')
  assert.deepEqual(decodeRanking('CADB', 4), [2, 0, 3, 1])
})

test('round trips albums of any size', () => {
  for (const n of [2, 63, 64, 65, 500]) {
    const order = range(n).reverse()
    const code = encodeRanking(order)
    assert.equal(code.length, n > 64 ? n * 2 : n)
    assert.deepEqual(decodeRanking(code, n), order)
  }
})

test('rejects codes that do not rank every song once', () => {
  for (const code of [undefined, '', 'CAD', 'CADBE', 'CADD', 'CADE', 'CA!B']) {
    assert.equal(decodeRanking(code, 4), null, String(code))
  }
})

test('album links round trip', () => {
  for (const link of [{}, { vs: 'CADB' }, { vs: 'CADB', you: 'ABCD' }]) {
    const { id, vs, you } = parseAlbumHash(albumHash('4aawyAB9vmqN3uQ7FjRGTy', link))
    assert.deepEqual({ id, vs, you }, { id: '4aawyAB9vmqN3uQ7FjRGTy', vs: link.vs, you: link.you })
  }
  assert.equal(parseAlbumHash('#other'), null)
  assert.equal(parseAlbumHash('#album=a/b'), null)
})

test('identical and reversed rankings', () => {
  const same = compareRankings([2, 0, 1, 3], [2, 0, 1, 3])
  assert.equal(same.percent, 100)
  assert.equal(same.biggestDifference, null)
  assert.deepEqual(same.sharedTop.map((r) => r.track), [2, 0])

  assert.equal(compareRankings(range(4), range(4).reverse()).percent, 0)
})

test('a single swapped pair is never shown as 100%', () => {
  const theirs = range(50)
  ;[theirs[0], theirs[1]] = [1, 0]
  assert.equal(compareRankings(range(50), theirs).percent, 99)
})

test('finds shared favorites and the biggest difference', () => {
  const c = compareRankings([0, 1, 2, 3, 4, 5], [1, 2, 3, 4, 5, 0])
  assert.deepEqual(c.sharedTop.map((r) => r.track), [1, 2])
  assert.deepEqual(c.biggestDifference, { track: 0, mine: 1, theirs: 6, diff: 5 })
  assert.equal(c.percent, 66) // 10 of 15 pairs
})
