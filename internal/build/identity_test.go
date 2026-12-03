// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package build

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// miniFilmDir is the repository's minifilm: three real chunks of one film.
var miniFilmDir = filepath.Join("..", "..", "third_party", "film-decoder", "replay", "testdata", "minifilm_fb1a1a72")

// TestIdentityOfFilmDirMatchesTheDecodeReport: for one film, the identity read from chunk_00 alone
// is the identity the full decode reports (map name, asset id, module, game build), and a folder
// holding only chunk_00 is enough to read it.
func TestIdentityOfFilmDirMatchesTheDecodeReport(t *testing.T) {
	// The minifilm is cut short: the decode refuses it once the identity is read, and the report it
	// returns with that refusal carries the identity.
	_, report, err := Build(context.Background(), Input{ChunkDir: miniFilmDir})
	if err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("the cut-short minifilm should be refused by the decode, got %v", err)
	}
	want := report.Identity()
	if want.MapModule == "" || want.Build == "" || want.MapAssetID == "" || want.MapName == "" {
		t.Fatalf("the decode's identity is incomplete: %+v", want)
	}

	only := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(miniFilmDir, "chunk_00.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(only, "chunk_00.bin"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := IdentityOfFilmDir(Input{ChunkDir: only})
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("identity from chunk_00 = %+v, decode report = %+v", got, want)
	}
}

// TestIdentityOfFilmDirRefusesLikeTheDecode: a chunk_00 that names no map is the decode's refusal,
// with the same advice, and a folder without chunk_00 is an error naming it.
func TestIdentityOfFilmDirRefusesLikeTheDecode(t *testing.T) {
	dir := t.TempDir()
	if _, err := IdentityOfFilmDir(Input{ChunkDir: dir}); err == nil || !strings.Contains(err.Error(), "chunk_00") {
		t.Fatalf("empty folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "chunk_00.bin"), []byte("not a film"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := IdentityOfFilmDir(Input{ChunkDir: dir}); err == nil || !strings.Contains(err.Error(), "pass --map") {
		t.Fatalf("unreadable chunk_00: %v", err)
	}
}
