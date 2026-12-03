// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"testing"

	"github.com/JGtm/halo-infinite-film-decoder/replay"
)

// filmActionsDoc has a human with two lives, a bot with one, and a life the film never named.
func filmActionsDoc() *replay.ReplayDocument {
	return &replay.ReplayDocument{
		Roster: []replay.RosterEntry{
			{XUID: "1", FilmIndex: 2, Name: "Alpha"},
			{FilmIndex: 4, Bot: true, Name: "Rook [bot]"},
		},
		Tracks: []replay.Track{
			{Slot: 600, XUID: "1", StartFrame: 0, EndFrame: 99},
			{Slot: 601, XUID: "1", StartFrame: 120, EndFrame: 400},
			{Slot: 610, Bot: "Rook [bot]", StartFrame: 10, EndFrame: 400},
			{Slot: 620, StartFrame: 0, EndFrame: 400},
		},
	}
}

// TestFilmActionsOf — a gesture or reload is given to the life its author has at the frame
// of the message; a reload written several times in a frame comes out that many times; a
// message with no life (unnamed player, frame before the first life) is left out.
func TestFilmActionsOf(t *testing.T) {
	doc := filmActionsDoc()
	doc.Gestures = []replay.Gesture{
		{T: 50, Ms: 1650, Place: 2, Kind: replay.GestureKindMelee},       // Alpha, first life
		{T: 130, Ms: 4290, Place: 2, Kind: replay.GestureKindThrowStart}, // Alpha, second life
		{T: 20, Ms: 660, Place: 4, Kind: replay.GestureKindMelee},        // the bot
		{T: 30, Ms: 990, Place: 9, Kind: replay.GestureKindMelee},        // a place nobody holds
		{T: 5, Ms: 165, Place: 4, Kind: replay.GestureKindMelee},         // before the bot's life
	}
	doc.Reloads = []replay.Reload{
		{T: 60, Ms: 1980, Place: 2},
		{T: 140, Ms: 4620, Place: 2, Copies: 2},
	}
	got := filmActionsOf(doc)
	want := []filmAction{
		{T: 50, Ms: 1650, Slot: 600, Kind: "melee"},
		{T: 130, Ms: 4290, Slot: 601, Kind: "throwStart"},
		{T: 20, Ms: 660, Slot: 610, Kind: "melee"},
		{T: 60, Ms: 1980, Slot: 600, Kind: "reload"},
		{T: 140, Ms: 4620, Slot: 601, Kind: "reload"},
		{T: 140, Ms: 4620, Slot: 601, Kind: "reload"},
		{T: 140, Ms: 4620, Slot: 601, Kind: "reload"},
	}
	if len(got) != len(want) {
		t.Fatalf("actions = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("action %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestPlaceLivesBetweenLives — a message written while the player is between two lives
// belongs to the life that just ended.
func TestPlaceLivesBetweenLives(t *testing.T) {
	lives := newPlaceLives(filmActionsDoc())
	if slot, ok := lives.slotAt(2, 110); !ok || slot != 600 {
		t.Fatalf("between lives: slot %d ok %v, want 600", slot, ok)
	}
	if _, ok := lives.slotAt(7, 110); ok {
		t.Fatal("a place with no roster entry has no life")
	}
}
