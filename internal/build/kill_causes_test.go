// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package build

import (
	"encoding/json"
	"testing"

	"github.com/JGtm/halo-infinite-film-decoder/decfilm"
	"github.com/JGtm/halo-infinite-film-decoder/replay"
	"github.com/JGtm/halo-infinite-film-decoder/types"
)

func causeKill(timeMS int, killer, victim string, category decfilm.Category) decfilm.Kill {
	k := decfilm.Kill{TimeMS: timeMS, Feed: decfilm.FeedTruth{Killer: killer}, Victim: victim}
	k.Source.Class = "weapon"
	k.Source.Category = category
	return k
}

// TestKillCausesOf — one cause per kill whose killer is resolved and has a published track:
// the feed's clock, both xuids (the victim absent when the feed does not name one), the
// source class and the damage modifier under its engine name.
func TestKillCausesOf(t *testing.T) {
	res := &decfilm.Result{BijectionDetermined: true, Kills: []decfilm.Kill{
		causeKill(30000, "Alpha", "Bravo", decfilm.CategoryHeadshot),
		causeKill(31000, "Alpha", "", decfilm.CategoryNone),
		causeKill(32000, "Ghost", "Bravo", decfilm.CategoryNone), // killer not in the death feed
		causeKill(33000, "Bravo", "Alpha", decfilm.CategoryNone), // killer has no published track
	}}
	deaths := []types.Death{{XUID: 1, Gamertag: "Alpha"}, {XUID: 2, Gamertag: "Bravo"}}
	tracks := []replay.Track{{Slot: 600, XUID: "1"}, {Slot: 601}}
	got := killCausesOf(res, deaths, tracks)
	want := []KillCause{
		{FeedMs: 30000, Killer: "1", Victim: "2", Class: "weapon", Category: "Headshot"},
		{FeedMs: 31000, Killer: "1", Class: "weapon"},
	}
	if len(got) != len(want) {
		t.Fatalf("causes = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("cause %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestKillCausesOfWithoutPublishableDecode — no killsource decode, or the line-by-line gate
// closed: the document publishes the silence.
func TestKillCausesOfWithoutPublishableDecode(t *testing.T) {
	if got := killCausesOf(nil, nil, nil); got != nil {
		t.Fatalf("nil pass: %+v", got)
	}
	res := &decfilm.Result{Kills: []decfilm.Kill{causeKill(1, "Alpha", "", decfilm.CategoryNone)}}
	deaths := []types.Death{{XUID: 1, Gamertag: "Alpha"}}
	if got := killCausesOf(res, deaths, []replay.Track{{XUID: "1"}}); got != nil {
		t.Fatalf("gate closed: %+v", got)
	}
}

// TestDocumentMarshalsFlat — the application's key sits at the root next to the decoder's,
// and survives a read back into the same type (the enrichment passes rely on it).
func TestDocumentMarshalsFlat(t *testing.T) {
	doc := Document{
		ReplayDocument: replay.ReplayDocument{MatchID: "m", SchemaVersion: replay.SchemaVersion},
		KillCauses:     []KillCause{{FeedMs: 5, Killer: "1", Class: "melee", Category: "SilentMelee"}},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"matchId", "schemaVersion", "killCauses"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("root key %q missing from %s", k, raw)
		}
	}
	var back Document
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.MatchID != "m" || len(back.KillCauses) != 1 || back.KillCauses[0].Category != "SilentMelee" {
		t.Fatalf("read back: %+v", back)
	}
}
