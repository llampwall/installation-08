// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * playbackStall.ts: time the viewer itself spent blocked the page, which the film must not run
 * over.
 *
 * The playback loop advances the film by the wall-clock time between two animation frames. When the
 * view poses the variant layer on a scene that is already playing, the pose is one long task
 * (batching, probe captures): the next frame finds that task's duration on the clock and would
 * jump the film forward by as much. The view notes the task here (`noteStall`), and the loop leaves
 * it out of the step (`stallWithin`).
 *
 * A stall counts only inside the step that contains it: one noted before playback began, or already
 * counted, shortens nothing.
 */

type Stall = { from: number; to: number }

let stalls: Stall[] = []

/** noteStall records that the page was blocked from `from` to `to` (`performance.now()` ms). */
export function noteStall(from: number, to: number): void {
  if (to > from) stalls.push({ from, to })
}

/**
 * stallWithin returns the blocked time inside the step `[from, to]`, and forgets the stalls the
 * step has passed; one that ends after `to` is kept for the step that reaches it.
 */
export function stallWithin(from: number, to: number): number {
  let blocked = 0
  stalls = stalls.filter((stall) => {
    blocked += Math.max(0, Math.min(stall.to, to) - Math.max(stall.from, from))
    return stall.to > to
  })
  return blocked
}

/** clearStalls forgets every noted stall (tests). */
export function clearStalls(): void {
  stalls = []
}
