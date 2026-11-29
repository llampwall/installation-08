// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
import { describe, expect, it } from 'vitest'

import { easeFloorDrop, FLOOR_DROP_HALF_LIFE_MS } from './floorDropEase'

describe('easeFloorDrop', () => {
  it('does not move on a zero step, so the first frame after a new floor is the old pose', () => {
    expect(easeFloorDrop(1.48, 0.07, 0)).toBe(1.48)
  })

  it('covers half the distance in one half-life', () => {
    expect(easeFloorDrop(1, 0, FLOOR_DROP_HALF_LIFE_MS)).toBeCloseTo(0.5)
    expect(easeFloorDrop(0, 2, FLOOR_DROP_HALF_LIFE_MS)).toBeCloseTo(1)
  })

  it('never overshoots the target, however long the step', () => {
    expect(easeFloorDrop(1.48, 0.07, 1e9)).toBeCloseTo(0.07)
    expect(easeFloorDrop(0.07, 1.48, 1e9)).toBeCloseTo(1.48)
    expect(easeFloorDrop(1, 1, 500)).toBe(1)
  })

  it('lands exactly on the target once it is within a hair, so the ease ends', () => {
    expect(easeFloorDrop(0.0701, 0.07, 10_000)).toBe(0.07)
    expect(easeFloorDrop(0.5, 0.07, 1)).not.toBe(0.07)
  })

  it('takes the same path whether the time comes in one step or in several', () => {
    let stepped = 1.48
    for (let i = 0; i < 10; i++) stepped = easeFloorDrop(stepped, 0.07, 50)
    expect(stepped).toBeCloseTo(easeFloorDrop(1.48, 0.07, 500), 6)
  })

  it('ignores a negative step', () => {
    expect(easeFloorDrop(1, 0, -100)).toBe(1)
  })
})
