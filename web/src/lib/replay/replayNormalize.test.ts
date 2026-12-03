// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * replayNormalize.test.ts — the boundary reads the PUBLISHED decoder's document: the renamed and
 * reshaped keys it carries (`damage`, `gestures`, `reloads`, the raw attach pose) and the root key
 * the application adds (`killCauses`).
 */
import { describe, expect, it } from 'vitest'

import type { ReplayDocument } from '@/lib/api/types'

import { normalizeReplayDocument } from './replayNormalize'
import { validateReplayDocument } from './replayDocumentSchema'

const base: ReplayDocument = {
  schemaVersion: 127,
  matchId: 'm',
  titleSlug: 'halo_infinite',
  frameCount: 10,
  bounds: { minX: 0, minY: 0, maxX: 10, maxY: 10 },
  tracks: [],
}

describe('normalizeReplayDocument, published decoder document', () => {
  it('reads damage[] as damages, whose victim slot and author slot are track slots', () => {
    const doc = normalizeReplayDocument({
      ...base,
      damage: [
        { t: 5, slot: 600, by: 601, effect: '1', shield: 12.5, body: 0 },
        { t: 6, slot: 600, effect: '2', shield: 0, body: 0 },
      ],
    })
    expect(doc.damages.map((d) => [d.t, d.slot, d.by])).toEqual([
      [5, 600, 601],
      [6, 600, undefined],
    ])
  })

  it('drops a damage row that names no victim life, and reads an absent layer as none', () => {
    const doc = normalizeReplayDocument({ ...base, damage: [{ t: 5, effect: '1', shield: 1, body: 0 }] })
    expect(doc.damages).toEqual([])
    expect(normalizeReplayDocument(base).damages).toEqual([])
  })

  it('gives the gestures and reloads, named by film player index, to the lives of their authors', () => {
    const doc = normalizeReplayDocument({
      ...base,
      roster: [{ xuid: '1', filmIndex: 3, name: 'A', seat: 3 }],
      tracks: [{ slot: 600, team: 0, xuid: '1', startFrame: 0, endFrame: 9, points: [] }],
      gestures: [{ t: 4, ms: 400, place: 3, kind: 'melee' }],
      reloads: [{ t: 6, ms: 600, place: 3 }],
    })
    expect(doc.actions).toEqual([
      { t: 4, ms: 400, slot: 600, kind: 'melee' },
      { t: 6, ms: 600, slot: 600, kind: 'reload' },
    ])
  })

  it("keeps the application's killCauses, and reads an absent key as none", () => {
    const cause = { feedMs: 3000, killer: '1', victim: '2', class: 'weapon', category: 'Headshot' }
    expect(normalizeReplayDocument({ ...base, killCauses: [cause] }).killCauses).toEqual([cause])
    expect(normalizeReplayDocument(base).killCauses).toEqual([])
  })

  it('dequantizes the raw attach pose once, over [-2, 2] u at the quantum midpoint', () => {
    const doc = normalizeReplayDocument({
      ...base,
      projectiles: [
        {
          t0: 1,
          p: [[0, 1, 1]],
          attach: { fromFrame: 3, parentSlot: 600, node: 22, pose: [0, 32768, 40000] },
        } as unknown as NonNullable<ReplayDocument['projectiles']>[number],
      ],
    })
    expect(doc.projectiles[0].attach).toEqual({ fromFrame: 3, parentSlot: 600, node: 22, pose: [-2, 0, 0.441] })
  })

  it('refuses an attach whose pose is not three numbers', () => {
    const doc = normalizeReplayDocument({
      ...base,
      projectiles: [
        { t0: 1, p: [[0, 1, 1]], attach: { fromFrame: 3, parentSlot: 600, node: 22, pose: [1, 2] } } as unknown as NonNullable<
          ReplayDocument['projectiles']
        >[number],
      ],
    })
    expect(doc.projectiles[0].attach).toBeUndefined()
  })
})

describe('validateReplayDocument, published decoder document', () => {
  it('accepts the root keys the decoder publishes, with the application key', () => {
    const published = {
      ...base,
      damage: [],
      gestures: [],
      reloads: [],
      announcements: [],
      attachments: [],
      chatter: [],
      eliminations: [],
      hits: [],
      medalLabels: {},
      medals: [],
      respawnCountdowns: [],
      roundClock: [],
      rules: {},
      scoreActions: [],
      shotStats: [],
      vitals: [],
      killCauses: [],
    }
    expect(validateReplayDocument(published)).toBeNull()
  })

  it('names a key of the previous copy as unknown: the document is not the published decoder\'s', () => {
    expect(validateReplayDocument({ ...base, damages: [] })).toEqual({ kind: 'unknownKeys', keys: ['damages'] })
    expect(validateReplayDocument({ ...base, actions: [] })).toEqual({ kind: 'unknownKeys', keys: ['actions'] })
  })
})
