// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * floorDropEase.ts: how the players' drop to the floor moves to a new value.
 *
 * The drop (the published origin's height above the floor) is measured against the ground
 * surfaces the scene holds. A variant layer posed after the map brings its own floor, so the drop
 * changes at that moment: a Forge map measured on the canvas alone reads 0 or the canvas ground,
 * and on the layer's floor a few hundredths of a unit. Applied at once on a scene that is already
 * playing, that is a step of the eye and of every body; eased, it is a short glide.
 */

/** The time the remaining distance halves in: about 95 % of the way after half a second. */
export const FLOOR_DROP_HALF_LIFE_MS = 120

/** Closer than this to the target, the drop lands on it and the ease ends. */
const SETTLE_EPSILON = 1e-3

/**
 * easeFloorDrop moves `current` toward `target` over `dtMs`. The path is the same whether the time
 * comes in one step or many, and never passes the target. A step of 0 or less does not move.
 */
export function easeFloorDrop(current: number, target: number, dtMs: number, halfLifeMs: number = FLOOR_DROP_HALF_LIFE_MS): number {
  if (current === target || dtMs <= 0) return current
  const next = target + (current - target) * 2 ** (-dtMs / halfLifeMs)
  return Math.abs(next - target) < SETTLE_EPSILON ? target : next
}
