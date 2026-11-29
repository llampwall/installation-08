// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package mapmesh

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/llampwall/infinite-theater-3d/internal/texcompress"
)

// layerGLB is a layer as the writer lays it out: a triangle (positions, indices) and one
// 8x8 PNG image, whose color is `shade`, read by one texture.
func layerGLB(t *testing.T, shade uint8) []byte {
	t.Helper()
	var bin bytes.Buffer
	for _, v := range []float32{0, 0, 0, 1, 0, 0, 0, 1, 0} {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	for _, i := range []uint16{0, 1, 2, 0} { // the fourth index pads the view to 8 bytes
		_ = binary.Write(&bin, binary.LittleEndian, i)
	}
	pix := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range pix.Pix {
		pix.Pix[i] = shade
	}
	var pb bytes.Buffer
	if err := png.Encode(&pb, pix); err != nil {
		t.Fatal(err)
	}
	imageAt := bin.Len()
	bin.Write(pb.Bytes())
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	js, err := json.Marshal(map[string]any{
		"asset":   map[string]any{"version": "2.0", "extras": map[string]any{BuildFormatKey: BuildFormat}},
		"buffers": []any{map[string]any{"byteLength": bin.Len()}},
		"bufferViews": []any{
			map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": 36},
			map[string]any{"buffer": 0, "byteOffset": 36, "byteLength": 8},
			map[string]any{"buffer": 0, "byteOffset": imageAt, "byteLength": pb.Len()},
		},
		"accessors": []any{
			map[string]any{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
			map[string]any{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"},
		},
		"images":    []any{map[string]any{"bufferView": 2, "mimeType": "image/png"}},
		"textures":  []any{map[string]any{"source": 0}},
		"materials": []any{map[string]any{"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}}},
		"meshes":    []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]any{"POSITION": 0}, "indices": 1, "material": 0}}}},
		"nodes":     []any{map[string]any{"mesh": 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var out bytes.Buffer
	for _, v := range []uint32{0x46546C67, 2, uint32(28 + len(js) + bin.Len()), uint32(len(js)), 0x4E4F534A} {
		_ = binary.Write(&out, binary.LittleEndian, v)
	}
	out.Write(js)
	_ = binary.Write(&out, binary.LittleEndian, uint32(bin.Len()))
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x004E4942))
	out.Write(bin.Bytes())
	return out.Bytes()
}

// putCounter counts the images written into a directory depot.
type putCounter struct {
	texcompress.DirDepot
	mu   sync.Mutex
	puts int
}

func (c *putCounter) Put(name string, data []byte) error {
	c.mu.Lock()
	c.puts++
	c.mu.Unlock()
	return c.DirDepot.Put(name, data)
}

// TestWriteGLBTextureDepot: two layers built with one depot, the second with the same image,
// leave the image in the depot once; each layer file holds the geometry and a reference to the
// image (no image bytes), and the second build does not encode it again.
func TestWriteGLBTextureDepot(t *testing.T) {
	dir := t.TempDir()
	depot := &putCounter{DirDepot: texcompress.DirDepot{Dir: filepath.Join(dir, "depot")}}
	var written []int64
	for _, name := range []string{"a.glb", "b.glb"} {
		src := layerGLB(t, 90)
		path := filepath.Join(dir, name)
		n, err := writeGLB(context.Background(), path, "k", texcompress.FormatKTX2, depot, progress{ktx2: true},
			func(w io.Writer) error { _, err := w.Write(src); return err })
		if err != nil {
			t.Fatal(err)
		}
		written = append(written, n)
	}
	if depot.puts != 1 {
		t.Errorf("%d images written to the depot, want 1 for two layers that share it", depot.puts)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "a.glb"))
	b, _ := os.ReadFile(filepath.Join(dir, "b.glb"))
	if !bytes.Equal(a, b) || int64(len(a)) != written[0] {
		t.Errorf("the layers differ: %d and %d bytes (reported %d)", len(a), len(b), written[0])
	}
	names, err := texcompress.ExternalImages(filepath.Join(dir, "a.glb"))
	if err != nil || len(names) != 1 || !depot.Has(names[0]) {
		t.Fatalf("references %v (%v), the depot holds them: %v", names, err, len(names) == 1 && depot.Has(names[0]))
	}
	if bytes.Contains(a, []byte("KTX ")) {
		t.Error("the layer file still carries image bytes")
	}
	extras, err := texcompress.AssetExtras(filepath.Join(dir, "a.glb"))
	if err != nil || extras[BuildFormatKey] == nil {
		t.Errorf("extras %v (%v): the build format must survive the passes", extras, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 { // a.glb, b.glb, depot/
		t.Errorf("%d entries left beside the layers, want the depot only", len(entries)-2)
	}
}
