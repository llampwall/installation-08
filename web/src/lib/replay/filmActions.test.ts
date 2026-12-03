// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
import { describe, expect, it } from 'vitest'

import type { ReplayDocument } from '@/lib/api/types'

import { filmActionsOf } from './filmActions'

type Raw = Pick<ReplayDocument, 'roster' | 'tracks' | 'gestures' | 'reloads'>

/** A human with two lives, a bot with one, and a life the film never named. */
function base(): Raw {
  return {
    roster: [
      { xuid: '1', filmIndex: 2, name: 'Alpha', seat: 2 },
      { xuid: '', filmIndex: 4, name: 'Rook [bot]', bot: true, seat: 4 },
    ],
    tracks: [
      { slot: 600, team: 0, xuid: '1', startFrame: 0, endFrame: 99, points: [] },
      { slot: 601, team: 0, xuid: '1', startFrame: 120, endFrame: 400, points: [] },
      { slot: 610, team: 1, bot: 'Rook [bot]', startFrame: 10, endFrame: 400, points: [] },
      { slot: 620, team: 1, startFrame: 0, endFrame: 400, points: [] },
    ],
  }
}

describe('filmActionsOf', () => {
  it('gives each gesture and reload to the life its author has at the frame', () => {
    const raw: Raw = {
      ...base(),
      gestures: [
        { t: 50, ms: 1650, place: 2, kind: 'melee' },
        { t: 130, ms: 4290, place: 2, kind: 'throwStart' },
        { t: 20, ms: 660, place: 4, kind: 'melee' },
      ],
      reloads: [{ t: 60, ms: 1980, place: 2 }],
    }
    expect(filmActionsOf(raw)).toEqual([
      { t: 50, ms: 1650, slot: 600, kind: 'melee' },
      { t: 130, ms: 4290, slot: 601, kind: 'throwStart' },
      { t: 20, ms: 660, slot: 610, kind: 'melee' },
      { t: 60, ms: 1980, slot: 600, kind: 'reload' },
    ])
  })

  it('repeats a reload written several times in a frame', () => {
    const raw: Raw = { ...base(), reloads: [{ t: 140, ms: 4620, place: 2, copies: 2 }] }
    expect(filmActionsOf(raw).map((a) => [a.slot, a.ms, a.kind])).toEqual([
      [601, 4620, 'reload'],
      [601, 4620, 'reload'],
      [601, 4620, 'reload'],
    ])
  })

  it('leaves out a message with no life: unknown place, frame before the first life', () => {
    const raw: Raw = {
      ...base(),
      gestures: [
        { t: 30, ms: 990, place: 9, kind: 'melee' },
        { t: 5, ms: 165, place: 4, kind: 'melee' },
      ],
    }
    expect(filmActionsOf(raw)).toEqual([])
  })

  it('gives a message written between two lives to the life that just ended', () => {
    const raw: Raw = { ...base(), gestures: [{ t: 110, ms: 3630, place: 2, kind: 'melee' }] }
    expect(filmActionsOf(raw)).toEqual([{ t: 110, ms: 3630, slot: 600, kind: 'melee' }])
  })

  it('reads a document without gestures, reloads, roster or tracks as no action', () => {
    expect(filmActionsOf({})).toEqual([])
  })
})
