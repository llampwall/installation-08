// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/llampwall/infinite-theater-3d/internal/mapmesh"
	"github.com/llampwall/infinite-theater-3d/internal/meshjobs"
	"github.com/llampwall/infinite-theater-3d/internal/store"
	"github.com/llampwall/infinite-theater-3d/internal/texcompress"
)

// depotLayerGLB is a current layer header whose images are the depot names `names` (the file
// holds no binary chunk: the checks under test read the header only).
func depotLayerGLB(t *testing.T, names ...string) []byte {
	t.Helper()
	var images []any
	for _, n := range names {
		images = append(images, map[string]any{"uri": n, "mimeType": texcompress.MimeKTX2})
	}
	js, err := json.Marshal(map[string]any{
		"asset": map[string]any{"version": "2.0", "extras": map[string]any{
			mapmesh.BuildFormatKey: mapmesh.BuildFormat, mapmesh.VariantRevisionKey: mapmesh.VariantRevision}},
		"images": images,
	})
	if err != nil {
		t.Fatal(err)
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	buf := binary.LittleEndian.AppendUint32(nil, 0x46546c67)
	buf = binary.LittleEndian.AppendUint32(buf, 2)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(20+len(js)))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(js)))
	buf = binary.LittleEndian.AppendUint32(buf, 0x4e4f534a)
	return append(buf, js...)
}

// putDepotTexture stores one image in the store's depot and returns its name.
func putDepotTexture(t *testing.T, root *store.Root, source string, data []byte) string {
	t.Helper()
	name := texcompress.TextureName([]byte(source), texcompress.ClassColor, texcompress.Preset(texcompress.ClassColor))
	if err := variantTextureDepot(root).Put(name, data); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestVariantTextureRoute(t *testing.T) {
	root := meshTestStore(t)
	h := newTestHandlers(root, nil)
	data := []byte("KTX2 image bytes")
	name := putDepotTexture(t, root, "source", data)

	rec := get(t, h, "/api/variant-textures/"+name, nil)
	if rec.Code != 200 || rec.Body.String() != string(data) {
		t.Fatal(rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control %q: a name stands for one content, the answer is cacheable for good", got)
	}
	if got := rec.Header().Get("Content-Type"); got != texcompress.MimeKTX2 {
		t.Errorf("Content-Type %q", got)
	}
	// Absent, and every name the depot cannot hold, is a JSON 404.
	missing := texcompress.TextureName([]byte("never put"), texcompress.ClassData, texcompress.Preset(texcompress.ClassData))
	for _, n := range []string{missing, "index.json", name + ".tmp", "texture-zz.ktx2", "..%2F" + name} {
		if rec := get(t, h, "/api/variant-textures/"+n, nil); rec.Code != 404 {
			t.Errorf("%s answered %d, want 404", n, rec.Code)
		}
	}
}

func TestVariantTexturesPresent(t *testing.T) {
	root := meshTestStore(t)
	name := putDepotTexture(t, root, "present", []byte("KTX2"))
	gone := texcompress.TextureName([]byte("absent"), texcompress.ClassColor, texcompress.Preset(texcompress.ClassColor))
	dir := t.TempDir()
	for file, names := range map[string][]string{
		"none.glb":    nil,
		"present.glb": {name},
		"partial.glb": {name, gone},
	} {
		if err := os.WriteFile(filepath.Join(dir, file), depotLayerGLB(t, names...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]bool{"none.glb": true, "present.glb": true, "partial.glb": false} {
		if got := variantTexturesPresent(root, filepath.Join(dir, file)); got != want {
			t.Errorf("%s: present %v, want %v", file, got, want)
		}
	}
	// The same check settles whether a layer on disk is ready: one without its images is rebuilt.
	if err := root.WriteFile(variantPath(root, "abc", "variant.glb"), depotLayerGLB(t, name, gone)); err != nil {
		t.Fatal(err)
	}
	module := variantJobKey("abc", meshjobs.QualityStandard)
	if jobModuleReady(root, module) || !jobModuleOutdated(root, module) {
		t.Error("a layer whose images left the depot must not be ready")
	}
	if err := variantTextureDepot(root).Put(gone, []byte("KTX2")); err != nil {
		t.Fatal(err)
	}
	if !jobModuleReady(root, module) || jobModuleOutdated(root, module) {
		t.Error("a layer whose images are all in the depot is ready")
	}
}

// TestVariantCacheNeedsItsTextures: a cached layer whose images are no longer in the depot is not
// copied out as the layer (it would load without them); the build runs instead, here failing on
// the game it cannot find.
func TestVariantCacheNeedsItsTextures(t *testing.T) {
	root := meshTestStore(t)
	if err := root.SaveMatchMeta("abc", store.Match{MatchID: "abc", MapModule: "map", Build: "build"}); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"stats-full.json": `{"MatchInfo":{"MapVariant":{"AssetId":"asset","VersionId":"version"}}}`, "stats.json": `{"gameVariantName":"Slayer"}`, "map.mvar": "variant"} {
		if err := root.WriteFile(variantPath(root, "abc", name), []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	key := variantCacheKey("asset", "version", "map", "build", "Slayer", meshjobs.QualityStandard, []byte("variant"))
	cache := filepath.Join(root.Dir(), "variant-cache", key+".glb")
	gone := texcompress.TextureName([]byte("absent"), texcompress.ClassColor, texcompress.Preset(texcompress.ClassColor))
	if err := root.WriteFile(cache, depotLayerGLB(t, gone)); err != nil {
		t.Fatal(err)
	}
	out := variantPath(root, "abc", "variant.glb")
	if _, err := buildMatchVariant(context.Background(), root, "abc", "missing-game", out, meshjobs.QualityStandard); err == nil {
		t.Fatal("a cached layer without its images was served")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the layer was copied out")
	}
	if err := variantTextureDepot(root).Put(gone, []byte("KTX2")); err != nil {
		t.Fatal(err)
	}
	if _, err := buildMatchVariant(context.Background(), root, "abc", "missing-game", out, meshjobs.QualityStandard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Error("the cached layer was not copied once its images were back")
	}
}

// TestBundleServesVariantTextures: the depot is a bundle library: its images stream in one
// request under the `variant-textures/` prefix, resolved by the same name rule as the GET route,
// and a name the depot cannot hold, a missing image and a path escape are 404 entries.
func TestBundleServesVariantTextures(t *testing.T) {
	root := meshTestStore(t)
	h := newTestHandlers(root, nil)
	a := putDepotTexture(t, root, "a", []byte("image-a"))
	b := putDepotTexture(t, root, "b", []byte("image-b"))
	missing := texcompress.TextureName([]byte("never put"), texcompress.ClassData, texcompress.Preset(texcompress.ClassData))
	want := []struct {
		entry  string
		status int
		data   string
	}{
		{"variant-textures/" + a, 200, "image-a"},
		{"variant-textures/" + b, 200, "image-b"},
		{"variant-textures/" + missing, 404, ""},
		{"variant-textures/index.json", 404, ""},
		{"variant-textures/../" + a, 404, ""},
	}
	var files []string
	for _, w := range want {
		files = append(files, w.entry)
	}
	rec := postBundle(t, h, files)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	for _, w := range want {
		f, s, d := readBundleEntry(t, rec.Body)
		if f != w.entry || s != w.status || string(d) != w.data {
			t.Errorf("entry %s: got %s %d %q, want %d %q", w.entry, f, s, d, w.status, w.data)
		}
	}
}
