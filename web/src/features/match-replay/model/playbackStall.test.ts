// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
import { beforeEach, describe, expect, it } from 'vitest'

import { clearStalls, noteStall, stallWithin } from './playbackStall'

describe('playbackStall', () => {
  beforeEach(() => clearStalls())

  it('reports the part of a stall that falls inside a step, once', () => {
    noteStall(1000, 1600)
    expect(stallWithin(900, 1700)).toBe(600)
    expect(stallWithin(900, 1700)).toBe(0)
  })

  it('counts only the overlap with the step', () => {
    noteStall(1000, 1600)
    expect(stallWithin(1200, 1300)).toBe(100)
  })

  it('keeps a stall the step has not reached yet', () => {
    noteStall(1000, 1600)
    expect(stallWithin(0, 800)).toBe(0)
    expect(stallWithin(800, 2000)).toBe(600)
  })

  it('drops a stall that ended before the step began: playback that starts later is not shortened', () => {
    noteStall(1000, 1600)
    expect(stallWithin(2000, 2016)).toBe(0)
    expect(stallWithin(900, 1700)).toBe(0)
  })

  it('ignores an empty or inverted stall', () => {
    noteStall(500, 500)
    noteStall(900, 800)
    expect(stallWithin(0, 5000)).toBe(0)
  })

  it('adds several stalls in one step', () => {
    noteStall(100, 200)
    noteStall(300, 450)
    expect(stallWithin(0, 1000)).toBe(250)
  })
})
