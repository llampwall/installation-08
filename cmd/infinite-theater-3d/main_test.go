// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	if err := run([]string{"decode-info", decoderMinifilm(t)}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"decode-info"}); err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Fatalf("missing argument: %v", err)
	}
	if err := run([]string{"decode-info", "missing-directory"}); err == nil {
		t.Fatal("missing directory succeeded")
	}
}
