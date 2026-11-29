// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"testing"

	"github.com/llampwall/infinite-theater-3d/internal/meshjobs"
)

// TestInterruptibleJobs pins the list of builds an awaited build may stop: the three coating
// libraries only. A job joins the list after its cancellation is audited (see interruptibleJob).
func TestInterruptibleJobs(t *testing.T) {
	yes := []string{meshjobs.JobWeapons, meshjobs.JobFirstPerson, meshjobs.JobSpartanPieces}
	no := []string{meshjobs.JobWeaponIcons, meshjobs.JobHudIcons, meshjobs.JobRanks, meshjobs.JobBackdrop,
		meshjobs.JobAnnouncer, "ctf_breaker", meshjobs.JobKey("ctf_breaker", meshjobs.QualityHigh), recodeJobKey("m1"), variantJobKey("m1", meshjobs.QualityStandard)}
	for _, m := range yes {
		if !interruptibleJob(m) {
			t.Errorf("%s is not interruptible, want interruptible", m)
		}
	}
	for _, m := range no {
		if interruptibleJob(m) {
			t.Errorf("%s is interruptible, want left to finish", m)
		}
	}
}
