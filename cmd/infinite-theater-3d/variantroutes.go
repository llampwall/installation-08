// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/llampwall/infinite-theater-3d/internal/mapmesh"
	"github.com/llampwall/infinite-theater-3d/internal/meshbuild"
	"github.com/llampwall/infinite-theater-3d/internal/meshjobs"
	"github.com/llampwall/infinite-theater-3d/internal/store"
)

const variantPrefix = "variant:"

func variantJobID(key string) (string, bool) {
	id, ok := strings.CutPrefix(key, variantPrefix)
	return id, ok && store.MatchIDValid(id)
}

// variantJobKey is a match variant's build key for a texture quality: variant:<id> for standard,
// variant:<id>.high for high (a separate job from standard).
func variantJobKey(id string, quality meshjobs.Quality) string {
	return variantPrefix + meshjobs.JobKey(id, quality)
}

// variantGLBName is a match variant's layer file for a texture quality: variant.glb for
// standard, variant.high.glb for high (a separate file, so a standard build stays valid beside
// a high one).
func variantGLBName(quality meshjobs.Quality) string {
	if quality == meshjobs.QualityHigh {
		return "variant.high.glb"
	}
	return "variant.glb"
}

// variantPreviewName is a match variant layer's preview file for a texture quality, beside
// variantGLBName's file: variant.preview.glb for standard, variant.high.preview.glb for high. It
// exists only while the layer is being built (see buildMatchVariant).
func variantPreviewName(quality meshjobs.Quality) string {
	return mapmesh.PreviewPath(variantGLBName(quality))
}

func variantPath(root *store.Root, id, name string) string {
	meta, _ := root.MatchMetaPath(id)
	return filepath.Join(filepath.Dir(meta), name)
}

var variantBuildRevision = sync.OnceValue(func() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
})

func variantCacheKey(asset, version, module, build, mode string, quality meshjobs.Quality, mvar []byte) string {
	revision := variantBuildRevision()
	if asset == "" || version == "" || module == "" || build == "" || revision == "" || len(mvar) == 0 {
		return ""
	}
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%q:%q:%q:%q:%q:%q:%q:%d:", asset, version, module, build, mode, quality, revision, mapmesh.BuildFormat)
	_, _ = h.Write(mvar)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// buildMatchVariant builds a match's variant layer into `out`. While the full layer is built, its
// image-less preview is written beside it (mapmesh.PreviewPath) for a viewer to show meanwhile;
// the preview is removed when the build starts (one left by a killed build) and when it ends,
// whatever the outcome, so it never outlives the build it stands in for.
func buildMatchVariant(ctx context.Context, root *store.Root, id, game, out string, quality meshjobs.Quality) (meshjobs.BuildResult, error) {
	preview := mapmesh.PreviewPath(out)
	removePreview(preview)
	defer removePreview(preview)
	meta, err := root.MatchMeta(id)
	if err != nil {
		return meshjobs.BuildResult{}, err
	}
	if meta.MapModule == "" {
		return meshjobs.BuildResult{}, fmt.Errorf("no map module for match %s", id)
	}
	mode, _, err := matchGameVariantName(root, id)
	if err != nil {
		return meshjobs.BuildResult{}, err
	}
	var payload matchPayload
	stats, statsErr := os.ReadFile(variantPath(root, id, "stats-full.json"))
	mvar, mvarErr := os.ReadFile(variantPath(root, id, "map.mvar"))
	cache := ""
	if statsErr == nil && mvarErr == nil && json.Unmarshal(stats, &payload) == nil {
		key := variantCacheKey(payload.Info.Map.ID, payload.Info.Map.Version, meta.MapModule, meta.Build, mode, quality, mvar)
		if key != "" {
			cache = filepath.Join(root.Dir(), "variant-cache", key+".glb")
			if glbVariantCurrent(cache) {
				if err := root.WriteCopy(out, cache); err == nil {
					info, err := os.Stat(out)
					if err == nil {
						return meshjobs.BuildResult{Bytes: info.Size()}, nil
					}
				}
			}
		}
	}
	opts := meshbuild.BuildVariantOptions{
		Map: meta.MapModule, Mvar: variantPath(root, id, "map.mvar"), GameRoot: game, Mode: mode, Quality: quality,
		Preview: preview,
	}
	summary, err := meshbuild.BuildVariant(ctx, opts, out, nil)
	if err != nil {
		return meshjobs.BuildResult{}, err
	}
	if cache != "" {
		if err := root.WriteCopy(cache, out); err != nil {
			slog.Warn("variant cache write failed", "err", err)
		}
	}
	return meshjobs.BuildResult{Bytes: summary.Bytes, Triangles: summary.Triangles}, nil
}

// removePreview deletes a preview file; an absent one is the normal case. Any other failure is
// logged: a preview that stays is announced by the state route until the next build clears it.
func removePreview(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("variant preview not removed", "file", filepath.Base(path), "err", err)
	}
}

// matchGameVariantName reads a stored match's game variant name (its mode) from stats.json; a
// missing file reports ok false, never an error.
func matchGameVariantName(root *store.Root, id string) (string, bool, error) {
	stats, err := os.ReadFile(variantPath(root, id, "stats.json"))
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	var facts struct {
		GameVariantName string `json:"gameVariantName"`
	}
	if err = json.Unmarshal(stats, &facts); err != nil {
		return "", false, err
	}
	return facts.GameVariantName, true, nil
}

func (h serverHandlers) variantMatch(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !store.MatchIDValid(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid match id"})
		return "", false
	}
	_, err := h.root.MatchMeta(id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "match_not_found", "id": id})
		return "", false
	}
	if err != nil {
		slog.Error("match meta", "id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return "", false
	}
	return id, true
}

func (h serverHandlers) variantHasMvar(w http.ResponseWriter, id string) bool {
	if hasMatchMvar(h.root, id) {
		return true
	}
	_, err := os.Stat(variantPath(h.root, id, "map.mvar"))
	if !errors.Is(err, os.ErrNotExist) {
		slog.Error("stat map variant", "id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return false
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "variant_no_mvar", "id": id})
	return false
}

func (h serverHandlers) handleVariant(w http.ResponseWriter, r *http.Request) {
	id, ok := h.variantMatch(w, r)
	if !ok {
		return
	}
	quality, ok := meshQualityFromRequest(w, r)
	if !ok {
		return
	}
	name, notBuilt := variantGLBName(quality), "variant_not_built"
	if r.URL.Query().Get("preview") == "1" {
		name, notBuilt = variantPreviewName(quality), "variant_preview_not_built"
	}
	f, err := os.Open(variantPath(h.root, id, name))
	if errors.Is(err, os.ErrNotExist) {
		if h.variantHasMvar(w, id) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": notBuilt, "id": id})
		}
		return
	}
	if err != nil {
		slog.Error("open variant", "id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return
	}
	defer f.Close()
	serveRevalidated(w, r, name, f)
}

func (h serverHandlers) handleVariantState(w http.ResponseWriter, r *http.Request) {
	id, ok := h.variantMatch(w, r)
	if !ok {
		return
	}
	quality, ok := meshQualityFromRequest(w, r)
	if !ok {
		return
	}
	if _, err := os.Stat(variantPath(h.root, id, variantGLBName(quality))); errors.Is(err, os.ErrNotExist) && !h.variantHasMvar(w, id) {
		return
	}
	if h.jobs == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "builds_unavailable"})
		return
	}
	snap := h.jobs.Snapshot(variantJobKey(id, quality))
	state := meshStateJSON(snap)
	// A layer being built may already have its preview: the viewer shows it until the full layer is ready.
	if (snap.State == meshjobs.StateQueued || snap.State == meshjobs.StateBuilding) && glbVariantCurrent(variantPath(h.root, id, variantPreviewName(quality))) {
		state["preview"] = true
	}
	writeJSON(w, http.StatusOK, state)
}

func (h serverHandlers) handleVariantBuild(w http.ResponseWriter, r *http.Request) {
	if !originAllowed(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "origin_not_allowed"})
		return
	}
	id, ok := h.variantMatch(w, r)
	if !ok {
		return
	}
	quality, ok := meshQualityFromRequest(w, r)
	if !ok {
		return
	}
	if !h.variantHasMvar(w, id) {
		return
	}
	if h.jobs == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "builds_unavailable"})
		return
	}
	// The viewer is waiting on this layer: it goes ahead of the background builds.
	snap := h.jobs.EnqueueFirst(variantJobKey(id, quality))
	status := http.StatusAccepted
	if snap.Ready() {
		status = http.StatusOK
	}
	writeJSON(w, status, meshStateJSON(snap))
}
