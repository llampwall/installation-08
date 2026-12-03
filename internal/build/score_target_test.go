// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package build

import "testing"

// TestScoreTarget pins the table's reading: a declared variant gives its victory score, an
// undeclared one gives no target (the timeline then publishes none).
func TestScoreTarget(t *testing.T) {
	cases := map[string]int{
		"Slayer:Arena":            50,
		"BTB:Slayer":              100,
		"CTF:Arena":               3,
		"Ranked:Strongholds":      250,
		"Arena:VIP":               10,
		"Event:Escalation Slayer": 11,
	}
	for variant, want := range cases {
		got, ok := scoreTarget(variant)
		if !ok || got != want {
			t.Errorf("scoreTarget(%q) = %d, %v; want %d, true", variant, got, ok, want)
		}
	}
	if got, ok := scoreTarget("Undeclared:Variant"); ok || got != 0 {
		t.Errorf("undeclared variant: got %d, %v; want no target", got, ok)
	}
	if got := len(scoreTargetByVariant); got != 47 {
		t.Errorf("table holds %d variants, want the 47 of the ported table", got)
	}
}
