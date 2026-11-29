// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package texcompress

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/llampwall/infinite-theater-3d/internal/basisu"
)

// countingDepot counts the images a pass writes into a directory depot.
type countingDepot struct {
	DirDepot
	mu   sync.Mutex
	puts []string
}

func (c *countingDepot) Put(name string, data []byte) error {
	c.mu.Lock()
	c.puts = append(c.puts, name)
	c.mu.Unlock()
	return c.DirDepot.Put(name, data)
}

// depotFiles lists the files of a depot directory.
func depotFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// imageURIs returns each image's uri and checks no image keeps a buffer view.
func imageURIs(t *testing.T, p parsed) []string {
	t.Helper()
	var uris []string
	for i, iv := range p.doc["images"].([]any) {
		im := iv.(map[string]any)
		if _, ok := im["bufferView"]; ok {
			t.Errorf("image %d keeps a buffer view in a depot layer", i)
		}
		if im["mimeType"] != MimeKTX2 {
			t.Errorf("image %d mime %v", i, im["mimeType"])
		}
		uri, _ := im["uri"].(string)
		uris = append(uris, uri)
	}
	return uris
}

// TestDepotLayersShareTextures: two layers that share four of their five images write those
// four once; the second layer encodes only its own image, both GLBs hold the geometry and
// references and no image bytes, and every depot file is a KTX2 image of the source it names.
func TestDepotLayersShareTextures(t *testing.T) {
	dir := t.TempDir()
	depot := &countingDepot{DirDepot: DirDepot{Dir: dir}}
	first, geometry := synthGLBSeed(t, 0, false)
	second, _ := synthGLBSeed(t, 40, false)

	out1, st1, err := CompressGLB(context.Background(), first, Options{Workers: 2, Depot: depot})
	if err != nil {
		t.Fatal(err)
	}
	if st1.Encoded != 5 || st1.Reused != 0 || len(depot.puts) != 5 {
		t.Fatalf("first layer: encoded %d reused %d puts %d", st1.Encoded, st1.Reused, len(depot.puts))
	}
	out2, st2, err := CompressGLB(context.Background(), second, Options{Workers: 2, Depot: depot})
	if err != nil {
		t.Fatal(err)
	}
	if st2.Encoded != 1 || st2.Reused != 4 || len(depot.puts) != 6 {
		t.Fatalf("second layer: encoded %d reused %d puts %d, want 1, 4, 6", st2.Encoded, st2.Reused, len(depot.puts))
	}
	if got := len(depotFiles(t, dir)); got != 6 {
		t.Errorf("%d depot files, want 6 (five images, one of them in two versions)", got)
	}

	p1, p2 := parse(t, out1), parse(t, out2)
	u1, u2 := imageURIs(t, p1), imageURIs(t, p2)
	held := DirDepot{Dir: dir}
	for i := range u1 {
		if (u1[i] == u2[i]) != (i != 2) {
			t.Errorf("image %d: layers name %s and %s", i, u1[i], u2[i])
		}
		if !held.Has(u1[i]) || !held.Has(u2[i]) {
			t.Errorf("image %d: a name the depot does not hold", i)
		}
	}
	for _, p := range []parsed{p1, p2} {
		views := p.doc["bufferViews"].([]any)
		if len(views) != 1 || !bytes.Equal(p.view(t, 0), geometry) {
			t.Errorf("a depot layer keeps %d views, want the geometry view alone", len(views))
		}
		if acc := p.doc["accessors"].([]any)[0].(map[string]any); acc["bufferView"].(float64) != 0 {
			t.Errorf("accessor view %v", acc["bufferView"])
		}
		if got := int(p.doc["buffers"].([]any)[0].(map[string]any)["byteLength"].(float64)); got != len(p.bin) {
			t.Errorf("buffer length %d, binary chunk %d", got, len(p.bin))
		}
		for i, tv := range p.doc["textures"].([]any) {
			tex := tv.(map[string]any)
			if _, ok := tex["source"]; ok {
				t.Errorf("texture %d keeps a source", i)
			}
			if tex["extensions"].(map[string]any)[extBasisu] == nil {
				t.Errorf("texture %d does not name KHR_texture_basisu", i)
			}
		}
	}
	// The depot file is the KTX2 the embedded pass writes for the same source.
	embedded, _, err := CompressGLB(context.Background(), first, Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	pe := parse(t, embedded)
	for i, im := range pe.doc["images"].([]any) {
		want := pe.view(t, int(im.(map[string]any)["bufferView"].(float64)))
		got, err := os.ReadFile(filepath.Join(dir, u1[i]))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("image %d: the depot file differs from the bytes the embedded pass writes", i)
		}
		if _, err := basisu.Decode(got, 0); err != nil {
			t.Errorf("image %d: %v", i, err)
		}
	}
}

// TestDepotKeepsPresentTexture: an image whose name the depot already holds is neither decoded
// nor encoded nor written again: a sentinel file under its name survives the pass untouched and
// the pass counts it reused.
func TestDepotKeepsPresentTexture(t *testing.T) {
	dir := t.TempDir()
	glb, _ := synthGLB(t)
	doc := parse(t, glb)
	view := func(i int) []byte {
		im := doc.doc["images"].([]any)[i].(map[string]any)
		return doc.view(t, int(im["bufferView"].(float64)))
	}
	g, err := openGLB(bytes.NewReader(glb), int64(len(glb)))
	if err != nil {
		t.Fatal(err)
	}
	classes := classify(g.doc)
	name := TextureName(view(3), classes[3], Preset(classes[3]))
	sentinel := []byte("already encoded")
	if err := os.WriteFile(filepath.Join(dir, name), sentinel, 0o644); err != nil {
		t.Fatal(err)
	}
	depot := &countingDepot{DirDepot: DirDepot{Dir: dir}}
	out, st, err := CompressGLB(context.Background(), glb, Options{Workers: 2, Depot: depot})
	if err != nil {
		t.Fatal(err)
	}
	if st.Reused != 1 || st.Encoded != 4 || len(depot.puts) != 4 {
		t.Fatalf("encoded %d reused %d puts %d", st.Encoded, st.Reused, len(depot.puts))
	}
	if got, _ := os.ReadFile(filepath.Join(dir, name)); !bytes.Equal(got, sentinel) {
		t.Error("the present texture was written again")
	}
	if uris := imageURIs(t, parse(t, out)); uris[3] != name {
		t.Errorf("image 3 is named %s, want %s", uris[3], name)
	}
}

// TestDepotKeepsEmbeddedImage: an image the pass leaves alone (already KTX2, embedded) keeps its
// bytes and its renumbered buffer view when the encoded images' views leave the binary chunk.
func TestDepotKeepsEmbeddedImage(t *testing.T) {
	glb, _ := synthGLBSeed(t, 0, true)
	before := parse(t, glb)
	kept := before.view(t, int(before.doc["images"].([]any)[4].(map[string]any)["bufferView"].(float64)))
	out, st, err := CompressGLB(context.Background(), glb, Options{Workers: 2, Depot: DirDepot{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if st.Encoded != 4 || st.Kept != 1 {
		t.Fatalf("encoded %d kept %d", st.Encoded, st.Kept)
	}
	p := parse(t, out)
	if views := p.doc["bufferViews"].([]any); len(views) != 2 {
		t.Fatalf("%d views, want the geometry and the embedded image", len(views))
	}
	last := p.doc["images"].([]any)[4].(map[string]any)
	if got := p.view(t, int(last["bufferView"].(float64))); !bytes.Equal(got, kept) {
		t.Error("the embedded image changed")
	}
	if _, ok := last["uri"]; ok {
		t.Error("the embedded image got a uri")
	}
}

// TestTextureName: the name follows the source bytes, the class and the encoder settings, and
// nothing else.
func TestTextureName(t *testing.T) {
	src := []byte("source image")
	base := TextureName(src, ClassData, Preset(ClassData))
	if base != TextureName(src, ClassData, Preset(ClassData)) {
		t.Error("the name is not stable")
	}
	rdo := Preset(ClassData)
	rdo.UASTCRDO = 1
	other := map[string]string{
		"class":  TextureName(src, ClassColor, Preset(ClassColor)),
		"source": TextureName([]byte("another image"), ClassData, Preset(ClassData)),
		"preset": TextureName(src, ClassData, rdo),
	}
	for what, name := range other {
		if name == base {
			t.Errorf("a different %s gives the same name", what)
		}
	}
	if !IsDepotName(base) || IsDepotName("texture-xyz.ktx2") || IsDepotName("../"+base) || IsDepotName(base+".tmp") {
		t.Errorf("IsDepotName on %q", base)
	}
}

// TestDirDepotPutIsSafeToRepeat: builds that put the same name at once, or one after the other,
// leave one complete file and no temporary file, and a name that is not a depot name is refused.
func TestDirDepotPutIsSafeToRepeat(t *testing.T) {
	dir := t.TempDir()
	d := DirDepot{Dir: filepath.Join(dir, "depot")}
	name := TextureName([]byte("x"), ClassColor, Preset(ClassColor))
	data := bytes.Repeat([]byte{7}, 4096)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- d.Put(name, data)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if err := d.Put(name, []byte("a later, different content")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(d.Dir, name)); !bytes.Equal(got, data) {
		t.Error("a present name was overwritten")
	}
	if names := depotFiles(t, d.Dir); len(names) != 1 || names[0] != name {
		t.Errorf("depot files %v, want only %s", names, name)
	}
	if err := d.Put("../escape.ktx2", data); err == nil {
		t.Error("a name outside the depot was accepted")
	}
	if d.Has(name + "x") {
		t.Error("Has answers for a name never put")
	}
}

// TestExternalImages: the references of a depot layer are read back from its header alone.
func TestExternalImages(t *testing.T) {
	dir := t.TempDir()
	glb, _ := synthGLB(t)
	out, _, err := CompressGLB(context.Background(), glb, Options{Workers: 2, Depot: DirDepot{Dir: dir}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "layer.glb")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	names, err := ExternalImages(path)
	if err != nil {
		t.Fatal(err)
	}
	want := imageURIs(t, parse(t, out))
	if len(names) != len(want) {
		t.Fatalf("%d references, want %d", len(names), len(want))
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("reference %d: %s, want %s", i, names[i], want[i])
		}
	}
}
