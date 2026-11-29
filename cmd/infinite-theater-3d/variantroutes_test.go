// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/llampwall/infinite-theater-3d/internal/mapmesh"
	"github.com/llampwall/infinite-theater-3d/internal/meshjobs"
	"github.com/llampwall/infinite-theater-3d/internal/store"
)

func TestVariantRoutes(t *testing.T) {
	root := meshTestStore(t)
	var calls atomic.Int32
	release := make(chan struct{})
	runner, err := meshjobs.New(func(ctx context.Context, key, game, out string) (meshjobs.BuildResult, error) {
		calls.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return meshjobs.BuildResult{}, ctx.Err()
		}
		return meshjobs.BuildResult{}, root.WriteFile(variantPath(root, "abc", "variant.glb"), []byte("glTF"))
	}, "", func(key string) bool {
		_, err := os.Stat(variantPath(root, "abc", "variant.glb"))
		return err == nil
	})
	if err != nil {
		t.Fatal(err)
	}
	runner.Start()
	t.Cleanup(func() { runner.Stop(time.Second) })
	h := newTestHandlers(root, runner)
	base := "/api/matches/abc/variant"
	rec := get(t, h, base+".glb", nil)
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "variant_no_mvar") {
		t.Fatal(rec.Code, rec.Body)
	}
	if err := root.WriteFile(variantPath(root, "abc", "map.mvar"), []byte("mvar")); err != nil {
		t.Fatal(err)
	}
	rec = get(t, h, base+".glb", nil)
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "variant_not_built") {
		t.Fatal(rec.Code, rec.Body)
	}
	rec = get(t, h, base+"/state", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "absent") {
		t.Fatal(rec.Code, rec.Body)
	}
	rec = postMesh(t, h, base+"/build", map[string]string{"Origin": "https://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code, rec.Body)
	}
	for i := 0; i < 2; i++ {
		rec = postMesh(t, h, base+"/build", nil)
		if rec.Code != 202 {
			t.Fatal(rec.Code, rec.Body)
		}
	}
	close(release)
	waitMeshReady(t, h, base+"/state")
	if calls.Load() != 1 {
		t.Fatalf("builds = %d", calls.Load())
	}
	rec = get(t, h, base+".glb", nil)
	if rec.Code != 200 || rec.Body.String() != "glTF" {
		t.Fatal(rec.Code, rec.Body)
	}
	// The browser keeps the built file and revalidates it: same file, 304 with no body.
	etag := rec.Header().Get("ETag")
	if etag == "" || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("validators: etag %q, cache-control %q", etag, rec.Header().Get("Cache-Control"))
	}
	rec = get(t, h, base+".glb", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatal(rec.Code, rec.Body.Len())
	}
	// A rebuild changes the file, so the old validator gets the new bytes.
	if err := root.WriteFile(variantPath(root, "abc", "variant.glb"), []byte("glTF2")); err != nil {
		t.Fatal(err)
	}
	rec = get(t, h, base+".glb", map[string]string{"If-None-Match": etag})
	if rec.Code != 200 || rec.Body.String() != "glTF2" {
		t.Fatal(rec.Code, rec.Body)
	}
}

// TestVariantQualityRoutes — a match variant's ?quality=high is a separate job
// (variant:<id>.high) and file (variant.high.glb) from standard, and an unknown quality
// name is a 400 on the variant routes.
func TestVariantQualityRoutes(t *testing.T) {
	root := meshTestStore(t)
	if err := root.WriteFile(variantPath(root, "abc", "map.mvar"), []byte("mvar")); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	nameOf := func(quality meshjobs.Quality) string {
		if quality == meshjobs.QualityHigh {
			return "variant.high.glb"
		}
		return "variant.glb"
	}
	runner, err := meshjobs.New(func(ctx context.Context, key, game, out string) (meshjobs.BuildResult, error) {
		calls.Add(1)
		// No SetDest here: the build writes its own quality-aware file name.
		_, quality := meshjobs.SplitQuality(key)
		return meshjobs.BuildResult{}, root.WriteFile(variantPath(root, "abc", nameOf(quality)), []byte("glTF"))
	}, "", func(key string) bool {
		_, quality := meshjobs.SplitQuality(key)
		_, statErr := os.Stat(variantPath(root, "abc", nameOf(quality)))
		return statErr == nil
	})
	if err != nil {
		t.Fatal(err)
	}
	runner.Start()
	t.Cleanup(func() { runner.Stop(time.Second) })
	h := newTestHandlers(root, runner)
	base := "/api/matches/abc/variant"

	// Unknown quality: 400 on GET (file + state) and POST build.
	for _, path := range []string{base + ".glb?quality=ultra", base + "/state?quality=ultra"} {
		rec := get(t, h, path, nil)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), "unknown_quality") {
			t.Fatalf("%s: status=%d body=%s, want 400 unknown_quality", path, rec.Code, rec.Body.String())
		}
	}
	rec := postMesh(t, h, base+"/build?quality=ultra", nil)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "unknown_quality") {
		t.Fatalf("build?quality=ultra: status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}

	// High builds to variant.high.glb under its own job; standard stays absent.
	rec = postMesh(t, h, base+"/build?quality=high", nil)
	if rec.Code != 202 {
		t.Fatalf("high build status = %d; body=%s", rec.Code, rec.Body.String())
	}
	body := waitMeshReady(t, h, base+"/state?quality=high")
	if !strings.Contains(body, `"quality":"high"`) {
		t.Fatalf("high state = %s, want quality high", body)
	}
	if _, err := os.Stat(variantPath(root, "abc", "variant.high.glb")); err != nil {
		t.Fatalf("variant.high.glb missing: %v", err)
	}
	if _, err := os.Stat(variantPath(root, "abc", "variant.glb")); !os.IsNotExist(err) {
		t.Fatalf("standard variant.glb created by a high build: %v", err)
	}
	rec = get(t, h, base+"/state", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "absent") {
		t.Fatalf("standard state after high build = %d %s, want absent", rec.Code, rec.Body.String())
	}

	// Standard builds beside it, as a second, separate job.
	postMesh(t, h, base+"/build", nil)
	waitMeshReady(t, h, base+"/state")
	if calls.Load() != 2 {
		t.Fatalf("builds = %d, want 2 (high and standard are separate jobs)", calls.Load())
	}
	if _, err := os.Stat(variantPath(root, "abc", "variant.glb")); err != nil {
		t.Fatalf("variant.glb missing: %v", err)
	}
	if rec := get(t, h, base+".glb", nil); rec.Code != 200 {
		t.Fatalf("standard variant status = %d", rec.Code)
	}
	if rec := get(t, h, base+".glb?quality=high", nil); rec.Code != 200 {
		t.Fatalf("high variant status = %d", rec.Code)
	}
}

func TestVariantCacheKeyTracksInputs(t *testing.T) {
	base := variantCacheKey("asset", "version", "map", "build", meshjobs.QualityStandard, []byte("variant"))
	if base == "" || base != variantCacheKey("asset", "version", "map", "build", meshjobs.QualityStandard, []byte("variant")) {
		t.Fatal("stable inputs must share a key")
	}
	for _, other := range []string{
		variantCacheKey("asset", "version2", "map", "build", meshjobs.QualityStandard, []byte("variant")),
		variantCacheKey("asset", "version", "map", "build", meshjobs.QualityHigh, []byte("variant")),
		variantCacheKey("asset", "version", "map", "build", meshjobs.QualityStandard, []byte("different")),
	} {
		if base == other {
			t.Fatal("different inputs shared a key")
		}
	}
	if variantCacheKey("asset", "", "map", "build", meshjobs.QualityStandard, []byte("variant")) != "" {
		t.Fatal("missing version must not be shared")
	}
}

// TestVariantCacheServesEveryMode: a map's layer holds the objects of every mode, so the cache
// key has no mode: a layer built once serves the same map played in any other mode (or with no
// known mode).
func TestVariantCacheServesEveryMode(t *testing.T) {
	root := meshTestStore(t)
	key := variantCacheKey("asset", "version", "map", "build", meshjobs.QualityStandard, []byte("variant"))
	path := filepath.Join(root.Dir(), "variant-cache", key+".glb")
	if err := root.WriteFile(path, formatGLB(t, mapmesh.BuildFormat, false, map[string]any{mapmesh.VariantRevisionKey: mapmesh.VariantRevision})); err != nil {
		t.Fatal(err)
	}
	for id, mode := range map[string]string{"abc": "Slayer:Arena", "def": "CTF:Arena", "abd": ""} {
		if err := root.SaveMatchMeta(id, store.Match{MatchID: id, MapModule: "map", Build: "build"}); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{
			"stats-full.json": `{"MatchInfo":{"MapVariant":{"AssetId":"asset","VersionId":"version"}}}`,
			"map.mvar":        "variant",
		}
		if mode != "" {
			files["stats.json"] = `{"gameVariantName":"` + mode + `"}`
		}
		for name, data := range files {
			if err := root.WriteFile(variantPath(root, id, name), []byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		out := variantPath(root, id, "variant.glb")
		if _, err := buildMatchVariant(context.Background(), root, id, "missing-game", out, meshjobs.QualityStandard); err != nil {
			t.Fatalf("%s (%q): %v", id, mode, err)
		}
		if !glbFormatCurrent(out) {
			t.Fatalf("%s (%q): the cached layer was not copied", id, mode)
		}
	}
}

// TestVariantStateCarriesModeLabels: the layer holds every mode's objects and the view hides the
// ones the match's mode does not create, so the state says which labels the mode activates.
func TestVariantStateCarriesModeLabels(t *testing.T) {
	root := meshTestStore(t)
	for id, mode := range map[string]string{"abc": "CTF:Arena", "def": "Slayer:Arena", "abd": ""} {
		if err := root.SaveMatchMeta(id, store.Match{MatchID: id, MapModule: "map", Build: "build"}); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile(variantPath(root, id, "map.mvar"), []byte("mvar")); err != nil {
			t.Fatal(err)
		}
		if mode != "" {
			if err := root.WriteFile(variantPath(root, id, "stats.json"), []byte(`{"gameVariantName":"`+mode+`"}`)); err != nil {
				t.Fatal(err)
			}
		}
	}
	runner, err := meshjobs.New(func(ctx context.Context, key, game, out string) (meshjobs.BuildResult, error) {
		return meshjobs.BuildResult{}, nil
	}, "", func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	h := newTestHandlers(root, runner)
	none := mapmesh.ModeLabelSet{Include: []int32{}, Exclude: []int32{}}
	for id, want := range map[string]mapmesh.ModeLabelSet{"abc": mapmesh.ModeLabels("CTF:Arena"), "def": none, "abd": none} {
		rec := get(t, h, "/api/matches/"+id+"/variant/state", nil)
		if rec.Code != 200 {
			t.Fatal(id, rec.Code, rec.Body)
		}
		var body struct {
			ModeLabels mapmesh.ModeLabelSet `json:"modeLabels"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(body.ModeLabels, want) {
			t.Errorf("%s: modeLabels %+v, want %+v", id, body.ModeLabels, want)
		}
	}
	if len(mapmesh.ModeLabels("CTF:Arena").Include) == 0 {
		t.Fatal("a CTF match must activate labels")
	}
}

func TestVariantBuildRevision(t *testing.T) {
	if variantBuildRevision() == "" {
		t.Fatal("running build needs a revision fingerprint")
	}
}
