import assert from 'node:assert/strict'
import test from 'node:test'
import { emojis, readRecentEmoji, recentEmojiEntries, rememberEmoji, searchEmoji, suggestEmoji } from '../src/emoji-search.ts'

test('searches English emoji names and keyword aliases', () => {
  assert.equal(searchEmoji('SOCCER')[0].unicode, '⚽')
  assert.ok(searchEmoji('hockey').some(item => item.unicode === '🏒'))
  assert.ok(searchEmoji('movie').some(item => item.unicode === '🎬'))
  assert.equal(searchEmoji('soc')[0].unicode, '⚽')
  assert.deepEqual(searchEmoji('xyzzy'), [])
})

test('browses Unicode flags, joined sequences and skin tones', () => {
  assert.ok(searchEmoji('').length > 3900)
  assert.ok(searchEmoji('United Kingdom').some(item => item.unicode === '🇬🇧'))
  for (const glyph of ['👩‍💻', '👍🏿', '❤️']) {
    assert.equal(searchEmoji(glyph)[0].unicode, glyph)
  }
  assert.ok(searchEmoji('thumbs up dark skin').some(item => item.unicode === '👍🏿'))
})

test('suggests emoji from the category name without repeating emoji already in the name', () => {
  assert.equal(suggestEmoji('A‑League')[0].unicode, '⚽')
  assert.equal(suggestEmoji('NHL Playoffs')[0].unicode, '🏒')
  assert.equal(suggestEmoji('Classic Movies')[0].unicode, '🎬')
  assert.ok(!suggestEmoji('🎬 Classic Movies').some(item => item.unicode === '🎬'))
  assert.deepEqual(suggestEmoji('xyzzy'), [])
})

test('recents stay unique, newest first and bounded across storage round trips', () => {
  const glyphs = emojis.slice(0, 15).map(item => item.unicode)
  const recents = glyphs.reduce((seen, glyph) => rememberEmoji(glyph, seen), [])
  const usedAgain = rememberEmoji(glyphs[6], recents)
  assert.equal(usedAgain.length, 12)
  assert.equal(usedAgain[0], glyphs[6])
  assert.equal(usedAgain[1], glyphs[14])
  assert.deepEqual(readRecentEmoji(JSON.stringify(['bad', ...usedAgain, usedAgain[0]])), usedAgain)
  assert.equal(recentEmojiEntries(usedAgain)[0].unicode, glyphs[6])
  assert.deepEqual(readRecentEmoji('corrupted'), [])
})
