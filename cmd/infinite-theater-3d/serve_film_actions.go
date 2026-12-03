// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

// serve_film_actions.go: the player's gestures as the ledger reads them, one list on the
// frame axis with the acting life's slot. The decoder publishes the gestures (`gestures[]`:
// melee, throwStart) and the reloads (`reloads[]`) by the author's film player index (`place`,
// the roster's `filmIndex`), not by track slot. The viewer reads them by slot (a life), so the
// place is resolved here to the life that player has at the frame of the message.

import (
	"sort"

	"github.com/JGtm/halo-infinite-film-decoder/replay"
)

// filmActionKindReload is the kind a reload carries in the merged list; the gestures keep
// the decoder's own kinds (replay.GestureKindMelee, replay.GestureKindThrowStart).
const filmActionKindReload = "reload"

// filmAction is one gesture of a life on the frame axis.
type filmAction struct {
	T    int
	Ms   int
	Slot uint32
	Kind string
}

// placeLives gives, per film player index, the player's lives in start order.
type placeLives map[int][]*replay.Track

// playerKey is the identity a roster entry and its lives share: the xuid, or, for a bot (no
// xuid), its name, which the entry and the lives write the same way. "" for no identity.
func playerKey(xuid, bot string) string {
	if xuid != "" {
		return xuid
	}
	if bot != "" {
		return "bot:" + bot
	}
	return ""
}

// newPlaceLives joins each roster entry to the lives of the same player. A life with no
// identity (not named by the film) belongs to no place.
func newPlaceLives(doc *replay.ReplayDocument) placeLives {
	byKey := map[string][]*replay.Track{}
	for i := range doc.Tracks {
		t := &doc.Tracks[i]
		if key := playerKey(t.XUID, t.Bot); key != "" {
			byKey[key] = append(byKey[key], t)
		}
	}
	out := placeLives{}
	for _, entry := range doc.Roster {
		key := playerKey(entry.XUID, botName(entry))
		lives := byKey[key]
		if key == "" || len(lives) == 0 {
			continue
		}
		sorted := append([]*replay.Track(nil), lives...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].StartFrame < sorted[j].StartFrame })
		out[entry.FilmIndex] = sorted
	}
	return out
}

// botName is the name a bot's roster entry shares with its lives; "" for a human.
func botName(entry replay.RosterEntry) string {
	if entry.Bot {
		return entry.Name
	}
	return ""
}

// slotAt is the slot of the life the player has at a frame: the latest life started by then.
// A message written while the player is between two lives belongs to the one that just ended.
func (p placeLives) slotAt(place, frame int) (uint32, bool) {
	var slot uint32
	found := false
	for _, life := range p[place] {
		if life.StartFrame > frame {
			break
		}
		slot, found = life.Slot, true
	}
	return slot, found
}

// filmActionsOf lists the gestures, then the reloads, each resolved to a life. A reload the
// decoder wrote several times in one frame (`copies`) comes out that many times more, as the
// viewer tells a reload start (written once) from the hands being taken (written again).
// A message whose author has no life at its frame is left out.
func filmActionsOf(doc *replay.ReplayDocument) []filmAction {
	lives := newPlaceLives(doc)
	var out []filmAction
	for _, g := range doc.Gestures {
		if slot, ok := lives.slotAt(g.Place, g.T); ok {
			out = append(out, filmAction{T: g.T, Ms: g.Ms, Slot: slot, Kind: g.Kind})
		}
	}
	for _, r := range doc.Reloads {
		slot, ok := lives.slotAt(r.Place, r.T)
		if !ok {
			continue
		}
		for range 1 + r.Copies {
			out = append(out, filmAction{T: r.T, Ms: r.Ms, Slot: slot, Kind: filmActionKindReload})
		}
	}
	return out
}
