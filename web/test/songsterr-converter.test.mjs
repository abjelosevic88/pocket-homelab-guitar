import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as alphaTab from '@coderline/alphatab'
import { SongsterrConverter } from '../src/songsterr/convert.ts'

const track = { partId: 0, instrumentId: 24, title: 'Guitar' }
const meta = { song_id: 1, revision_id: 1, image: '', title: 'Voice fixture', artist: '', url: '', tracks: [track] }
const rest = { duration: [1, 4], rest: true }
const note = (fret, string = 0) => ({ duration: [1, 4], notes: [{ fret, string }] })

function roundTrip(measures) {
  const gp = new SongsterrConverter(alphaTab).toGp7(meta, [{ trackMeta: track, revision: { measures } }])
  return alphaTab.importer.ScoreLoader.loadScoreFromBytes(gp, new alphaTab.Settings())
}

test('inactive voices round-trip as empty without hiding rests inside a played voice', () => {
  const melody = { beats: [note(5), rest, note(7), note(8)] }
  const score = roundTrip([
    { voices: [melody] },
    { voices: [melody, { rest: true }] },
    { voices: [melody, { beats: [rest, rest, rest, rest] }] },
    { voices: [melody, { beats: [note(3, 1), rest, note(4, 1), rest] }] },
    { voices: [{ rest: true }, { beats: [note(9, 1), rest, rest, rest] }] },
  ])
  const bars = score.tracks[0].staves[0].bars

  for (const bar of bars.slice(0, 3)) {
    assert.equal(bar.voices.length, 2)
    assert.equal(bar.voices[1].isEmpty, true)
    assert.equal(bar.voices[0].beats[1].isRest, true)
    assert.equal(bar.voices[0].beats[1].isEmpty, false)
    assert.deepEqual(bar.voices[0].beats.flatMap(b => b.notes.map(n => [n.fret, b.playbackStart])), [[5, 0], [7, 1920], [8, 2880]])
  }
  assert.equal(bars[3].voices[1].beats[2].notes[0].fret, 4)
  assert.equal(bars[4].voices[0].isEmpty, true)
  assert.equal(bars[4].voices[1].beats[0].notes[0].fret, 9)
})

test('fully silent bars retain their duration and text on rests survives', () => {
  const score = roundTrip([
    { signature: [3, 8], voices: [{ rest: true }, { rest: true }] },
    { voices: [{ beats: [note(5)] }, { beats: [{ ...rest, text: 'Let ring' }] }] },
  ])
  const [silent, annotated] = score.tracks[0].staves[0].bars

  assert.equal(silent.voices[0].isEmpty, false)
  assert.equal(silent.voices[0].isRestOnly, true)
  assert.equal(silent.voices[0].calculateDuration(), silent.masterBar.calculateDuration())
  assert.equal(silent.voices[1].isEmpty, true)
  assert.equal(annotated.voices[1].beats[0].text, 'Let ring')
})
