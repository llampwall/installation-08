// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * filmActions.ts — THE PLAYER'S GESTURES, BY LIFE.
 *
 * The decoder publishes the gestures (`gestures[]`: `melee`, `throwStart`) and the reloads
 * (`reloads[]`) under their author's FILM PLAYER INDEX (`place`, the roster's `filmIndex`), and
 * not under a track slot: the film writes them that way, and a player's lives (`tracks[]`, one
 * slot per life) are a later reading. The viewer reads them by life, so the boundary
 * (`normalizeReplayDocument`) resolves each place to the life that player has at the frame of the
 * message and hands rendering one list, `actions`, with the slot.
 *
 * THE JOIN: place -> roster entry (`filmIndex`) -> the player's identity key (`rosterEntryKey`:
 * the xuid, or `bot:<name>` for a bot) -> that player's lives -> the latest life started by the
 * message's frame. A message written while the player is between two lives belongs to the life
 * that just ended. A message whose author has no life at its frame (a place nobody holds, a
 * life the film never named, a frame before the first life) is left out: no slot is guessed.
 *
 * THE ORDER IS PART OF THE CONTRACT: the gestures, then the reloads, each in the document's
 * order. The ledger the server builds indexes the same list (`action/<i>`,
 * `cmd/infinite-theater-3d/serve_film_actions.go`), and the viewer's draw record names the same ids.
 *
 * A reload the decoder wrote several times in one frame (`copies`) comes out that many times more:
 * the viewer tells a reload START (written once at an instant) from the hands being taken (the
 * same instant written again), see `reloadStarts.ts`.
 */
import type { ReplayDocument } from '@/lib/api/types'

import { botKey, rosterEntryKey } from './rosterLogic'

/** A gesture of a life on the frame axis, as rendering reads it. */
export interface ReplayActionReady {
  /** Frame of the message, on the tracks' axis. */
  t: number
  /** Instant of the message in milliseconds from the grid's origin. */
  ms: number
  /** The acting life's slot. */
  slot: number
  /** `reload`, `melee` or `throwStart`. */
  kind: string
}

type ActionSource = Partial<Pick<ReplayDocument, 'roster' | 'tracks' | 'gestures' | 'reloads'>>

/** The kind a reload carries in the merged list; the gestures keep the decoder's own kinds. */
const RELOAD_KIND = 'reload'

/** placeLives: per film player index, the player's lives (slot, first frame) in start order. */
function placeLives(raw: ActionSource): Map<number, { slot: number; start: number }[]> {
  const byKey = new Map<string, { slot: number; start: number }[]>()
  for (const track of raw.tracks ?? []) {
    const key = track.xuid || (track.bot ? botKey(track.bot) : '')
    if (!key) continue
    const lives = byKey.get(key) ?? []
    lives.push({ slot: track.slot, start: track.startFrame ?? 0 })
    byKey.set(key, lives)
  }
  const out = new Map<number, { slot: number; start: number }[]>()
  for (const entry of raw.roster ?? []) {
    const lives = byKey.get(rosterEntryKey(entry))
    if (lives) out.set(entry.filmIndex, [...lives].sort((a, b) => a.start - b.start))
  }
  return out
}

/** filmActionsOf: the gestures, then the reloads, each given to the life its author has at its frame. */
export function filmActionsOf(raw: ActionSource): ReplayActionReady[] {
  const lives = placeLives(raw)
  const slotAt = (place: number, frame: number): number | undefined => {
    let slot: number | undefined
    for (const life of lives.get(place) ?? []) {
      if (life.start > frame) break
      slot = life.slot
    }
    return slot
  }
  const out: ReplayActionReady[] = []
  for (const g of raw.gestures ?? []) {
    const slot = slotAt(g.place, g.t)
    if (slot !== undefined) out.push({ t: g.t, ms: g.ms, slot, kind: g.kind })
  }
  for (const r of raw.reloads ?? []) {
    const slot = slotAt(r.place, r.t)
    if (slot === undefined) continue
    for (let n = 0; n <= (r.copies ?? 0); n++) out.push({ t: r.t, ms: r.ms, slot, kind: RELOAD_KIND })
  }
  return out
}
