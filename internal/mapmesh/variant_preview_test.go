// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package mapmesh

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/llampwall/infinite-theater-3d/internal/texcompress"
)

// bareGLB is a GLB with no geometry and no image (one empty 4-byte buffer, which the geometry
// pass requires): what a preview of an empty layer looks like.
func bareGLB(t *testing.T) []byte {
	t.Helper()
	js, err := json.Marshal(map[string]any{
		"asset":   map[string]any{"version": "2.0", "extras": map[string]any{PreviewKey: true}},
		"buffers": []any{map[string]any{"byteLength": 4}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var out bytes.Buffer
	for _, v := range []uint32{0x46546C67, 2, uint32(28 + len(js) + 4), uint32(len(js)), 0x4E4F534A} {
		_ = binary.Write(&out, binary.LittleEndian, v)
	}
	out.Write(js)
	for _, v := range []uint32{4, 0x004E4942, 0} {
		_ = binary.Write(&out, binary.LittleEndian, v)
	}
	return out.Bytes()
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// TestWriteLayerGLBPreviewFirst: the preview is on disk, whole, before the full file's writer
// starts (and so before its images are encoded), the full file is not there yet at that moment,
// and both end as finished files with no intermediate left.
func TestWriteLayerGLBPreviewFirst(t *testing.T) {
	dir := t.TempDir()
	path, preview := filepath.Join(dir, "variant.glb"), filepath.Join(dir, "variant.preview.glb")
	var previewThere, fullThere bool
	writePreview := func(w io.Writer) error { _, err := w.Write(bareGLB(t)); return err }
	write := func(w io.Writer) error {
		_, perr := os.Stat(preview)
		_, ferr := os.Stat(path)
		previewThere, fullThere = perr == nil, ferr == nil
		_, err := w.Write(oneImageGLB(t))
		return err
	}
	n, err := writeLayerGLB(context.Background(), path, preview, "k", texcompress.FormatKTX2, progress{ktx2: true}, writePreview, write)
	if err != nil {
		t.Fatal(err)
	}
	if !previewThere {
		t.Error("the full writer started before the preview was written")
	}
	if fullThere {
		t.Error("the full file existed before its writer ran")
	}
	if got, _ := os.ReadFile(preview); !bytes.Contains(got, []byte(PreviewKey)) || bytes.Contains(got, []byte(texcompress.MimeKTX2)) {
		t.Errorf("preview file is not the image-less document: %q", got)
	}
	if got, _ := os.ReadFile(path); !bytes.Contains(got, []byte(texcompress.MimeKTX2)) {
		t.Error("the full file lost its KTX2 image")
	}
	if info, _ := os.Stat(path); info == nil || info.Size() != n {
		t.Errorf("reported size %d is not the full file's", n)
	}
	if got := names(t, dir); len(got) != 2 {
		t.Errorf("files left: %v, want only the preview and the full file", got)
	}
}

// TestWriteLayerGLBPreviewFailure: a preview that cannot be written is logged and dropped; the
// build goes on and leaves no partial preview behind.
func TestWriteLayerGLBPreviewFailure(t *testing.T) {
	dir := t.TempDir()
	path, preview := filepath.Join(dir, "variant.glb"), filepath.Join(dir, "variant.preview.glb")
	writePreview := func(w io.Writer) error { _, _ = w.Write([]byte("half")); return errors.New("boom") }
	write := func(w io.Writer) error { _, err := w.Write(oneImageGLB(t)); return err }
	if _, err := writeLayerGLB(context.Background(), path, preview, "k", texcompress.FormatPNG, progress{}, writePreview, write); err != nil {
		t.Fatalf("a failed preview failed the build: %v", err)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != "variant.glb" {
		t.Errorf("files left: %v, want only the full file", got)
	}
}

// TestWriteLayerGLBNoPreviewPath: without a preview path nothing is written for it (the CLI
// builds, and the build that has no viewer waiting).
func TestWriteLayerGLBNoPreviewPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "variant.glb")
	writePreview := func(io.Writer) error { t.Error("preview writer called without a preview path"); return nil }
	write := func(w io.Writer) error { _, err := w.Write(oneImageGLB(t)); return err }
	if _, err := writeLayerGLB(context.Background(), path, "", "k", texcompress.FormatPNG, progress{}, writePreview, write); err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("files left: %v", got)
	}
}

// TestWriteLayerGLBCancelled: a build cancelled during the preview does not go on to the full file.
func TestWriteLayerGLBCancelled(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	writePreview := func(w io.Writer) error { cancel(); _, err := w.Write(bareGLB(t)); return err }
	write := func(io.Writer) error { t.Error("full writer ran after the build was cancelled"); return nil }
	_, err := writeLayerGLB(ctx, filepath.Join(dir, "variant.glb"), filepath.Join(dir, "variant.preview.glb"), "k", texcompress.FormatPNG, progress{}, writePreview, write)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v, want context.Canceled", err)
	}
}

// TestPreviewExtras: the preview's asset extras are the full file's plus the preview marker, on a copy.
func TestPreviewExtras(t *testing.T) {
	full := map[string]any{"mapId": "m", VariantRevisionKey: VariantRevision}
	got := previewExtras(full)
	if got[PreviewKey] != true || got["mapId"] != "m" || got[VariantRevisionKey] != VariantRevision {
		t.Errorf("preview extras %v", got)
	}
	if _, marked := full[PreviewKey]; marked {
		t.Error("the full file's extras were marked as a preview")
	}
}
