// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// decoderModule is the published film decoder, whose test data this package's tests borrow.
const decoderModule = "github.com/JGtm/halo-infinite-film-decoder"

// decoderMinifilm returns the folder of the decoder module's minifilm fixture (the first
// bytes of a stored match's film chunks), read from the module the build already fetched:
// the application keeps no copy of the decoder's test data.
func decoderMinifilm(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", decoderModule).Output()
	if err != nil {
		t.Fatalf("locate the %s module: %v", decoderModule, err)
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		t.Fatalf("the %s module has no directory", decoderModule)
	}
	return filepath.Join(dir, "replay", "testdata", "minifilm_fb1a1a72")
}
