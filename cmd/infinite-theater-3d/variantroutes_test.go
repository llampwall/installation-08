// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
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
	base := variantCacheKey("asset", "version", "map", "build", "Slayer", meshjobs.QualityStandard, []byte("variant"))
	if base == "" || base != variantCacheKey("asset", "version", "map", "build", "Slayer", meshjobs.QualityStandard, []byte("variant")) {
		t.Fatal("stable inputs must share a key")
	}
	for _, other := range []string{
		variantCacheKey("asset", "version2", "map", "build", "Slayer", meshjobs.QualityStandard, []byte("variant")),
		variantCacheKey("asset", "version", "map", "build", "CTF", meshjobs.QualityStandard, []byte("variant")),
		variantCacheKey("asset", "version", "map", "build", "Slayer", meshjobs.QualityHigh, []byte("variant")),
		variantCacheKey("asset", "version", "map", "build", "Slayer", meshjobs.QualityStandard, []byte("different")),
	} {
		if base == other {
			t.Fatal("different inputs shared a key")
		}
	}
	if variantCacheKey("asset", "", "map", "build", "Slayer", meshjobs.QualityStandard, []byte("variant")) != "" {
		t.Fatal("missing version must not be shared")
	}
}

func TestVariantCacheReusesLayer(t *testing.T) {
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
	path := filepath.Join(root.Dir(), "variant-cache", key+".glb")
	if err := root.WriteFile(path, formatGLB(t, mapmesh.BuildFormat, false, map[string]any{mapmesh.VariantRevisionKey: mapmesh.VariantRevision})); err != nil {
		t.Fatal(err)
	}
	out := variantPath(root, "abc", "variant.glb")
	if _, err := buildMatchVariant(context.Background(), root, "abc", "missing-game", out, meshjobs.QualityStandard); err != nil {
		t.Fatal(err)
	}
	if !glbFormatCurrent(out) {
		t.Fatal("cached layer was not copied")
	}
}

func TestVariantBuildRevision(t *testing.T) {
	if variantBuildRevision() == "" {
		t.Fatal("running build needs a revision fingerprint")
	}
}

// previewGLB is a preview GLB as the build leaves it: the current build format and variant
// revision, marked as a preview.
func previewGLB(t *testing.T) []byte {
	t.Helper()
	return formatGLB(t, mapmesh.BuildFormat, false, map[string]any{
		mapmesh.VariantRevisionKey: mapmesh.VariantRevision, mapmesh.PreviewKey: true,
	})
}

// TestVariantPreviewRoutes: while the layer builds, its preview is announced in the state and
// served on `variant.glb?preview=1` (quality-aware, beside the full file); the full file's own
// route still answers "not built"; once the layer is ready the state stops announcing it.
func TestVariantPreviewRoutes(t *testing.T) {
	root := meshTestStore(t)
	if err := root.WriteFile(variantPath(root, "abc", "map.mvar"), []byte("mvar")); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	runner, err := meshjobs.New(func(ctx context.Context, key, game, out string) (meshjobs.BuildResult, error) {
		close(started)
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

	if rec := postMesh(t, h, base+"/build", nil); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Code, rec.Body)
	}
	<-started
	// Building, no preview yet: nothing announced, nothing served.
	if rec := get(t, h, base+"/state", nil); strings.Contains(rec.Body.String(), `"preview"`) {
		t.Fatalf("preview announced before it exists: %s", rec.Body)
	}
	rec := get(t, h, base+".glb?preview=1", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "variant_preview_not_built") {
		t.Fatal(rec.Code, rec.Body)
	}
	// The build writes its preview: announced and served; the full file is still not built.
	want := previewGLB(t)
	if err := root.WriteFile(variantPath(root, "abc", "variant.preview.glb"), want); err != nil {
		t.Fatal(err)
	}
	if rec := get(t, h, base+"/state", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"preview":true`) {
		t.Fatalf("preview not announced: %d %s", rec.Code, rec.Body)
	}
	if rec := get(t, h, base+".glb?preview=1", nil); rec.Code != 200 || rec.Body.String() != string(want) {
		t.Fatalf("preview not served: %d (%d bytes)", rec.Code, rec.Body.Len())
	}
	if rec := get(t, h, base+".glb", nil); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "variant_not_built") {
		t.Fatalf("the full file's route answered %d %s", rec.Code, rec.Body)
	}
	// A preview left by an older build is not announced.
	stale := formatGLB(t, mapmesh.BuildFormat-1, false, map[string]any{mapmesh.VariantRevisionKey: mapmesh.VariantRevision})
	if err := root.WriteFile(variantPath(root, "abc", "variant.preview.glb"), stale); err != nil {
		t.Fatal(err)
	}
	if rec := get(t, h, base+"/state", nil); strings.Contains(rec.Body.String(), `"preview"`) {
		t.Fatalf("a preview of an older build is announced: %s", rec.Body)
	}
	if err := root.WriteFile(variantPath(root, "abc", "variant.preview.glb"), want); err != nil {
		t.Fatal(err)
	}
	// Ready: the full file is the layer, the state no longer speaks of a preview.
	close(release)
	if body := waitMeshReady(t, h, base+"/state"); strings.Contains(body, `"preview"`) {
		t.Fatalf("a ready layer announces a preview: %s", body)
	}
	// High quality has its own preview file: the standard one is not served for it.
	rec = get(t, h, base+".glb?quality=high&preview=1", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "variant_preview_not_built") {
		t.Fatalf("high-quality preview route: %d %s", rec.Code, rec.Body)
	}
}

// TestVariantBuildRemovesPreview: a preview is a stand-in for the build in progress. It is
// cleared when a build starts (a stale one from a killed build) and when it ends, whether the
// layer came from the cache or the build failed; the full file is never touched.
func TestVariantBuildRemovesPreview(t *testing.T) {
	root := meshTestStore(t)
	if err := root.SaveMatchMeta("abc", store.Match{MatchID: "abc", MapModule: "map", Build: "build"}); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"stats-full.json": `{"MatchInfo":{"MapVariant":{"AssetId":"asset","VersionId":"version"}}}`, "stats.json": `{"gameVariantName":"Slayer"}`, "map.mvar": "variant"} {
		if err := root.WriteFile(variantPath(root, "abc", name), []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	out := variantPath(root, "abc", "variant.glb")
	preview := mapmesh.PreviewPath(out)
	if preview != variantPath(root, "abc", "variant.preview.glb") {
		t.Fatalf("preview path %s", preview)
	}
	stale := func() {
		if err := root.WriteFile(preview, previewGLB(t)); err != nil {
			t.Fatal(err)
		}
	}

	// A build that fails (no game here): the stale preview is gone, and so is no new one.
	stale()
	if _, err := buildMatchVariant(context.Background(), root, "abc", "missing-game", out, meshjobs.QualityStandard); err == nil {
		t.Fatal("build without a game succeeded")
	}
	if _, err := os.Stat(preview); !os.IsNotExist(err) {
		t.Fatalf("a failed build left its preview: %v", err)
	}

	// A layer served from the variant cache: no preview to show, and none left.
	key := variantCacheKey("asset", "version", "map", "build", "Slayer", meshjobs.QualityStandard, []byte("variant"))
	cached := filepath.Join(root.Dir(), "variant-cache", key+".glb")
	if err := root.WriteFile(cached, formatGLB(t, mapmesh.BuildFormat, false, map[string]any{mapmesh.VariantRevisionKey: mapmesh.VariantRevision})); err != nil {
		t.Fatal(err)
	}
	stale()
	if _, err := buildMatchVariant(context.Background(), root, "abc", "missing-game", out, meshjobs.QualityStandard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(preview); !os.IsNotExist(err) {
		t.Fatalf("a cached layer left a preview: %v", err)
	}
	if !glbFormatCurrent(out) {
		t.Fatal("the full file was not copied")
	}
}
