// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

// serve_variant_textures.go — the shared texture depot of the match variant layers: the KTX2
// images of every Forge layer, stored once under a name derived from their source image
// (texcompress.TextureName), and the route that serves them. A layer's GLB (variant.glb)
// names its images by that name; the viewer resolves each against /api/variant-textures/.
package main

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/llampwall/infinite-theater-3d/internal/store"
	"github.com/llampwall/infinite-theater-3d/internal/texcompress"
)

// variantTexturesDir is the depot folder inside the store's data directory.
func variantTexturesDir(root *store.Root) string {
	return filepath.Join(root.Dir(), "variant-textures")
}

// variantTextureDepot is the depot the variant builds put their images in.
func variantTextureDepot(root *store.Root) texcompress.DirDepot {
	return texcompress.DirDepot{Dir: variantTexturesDir(root)}
}

// variantTexturesPresent says whether every image the layer at `path` names is in the depot. A
// layer whose images were removed (the folder deleted by hand) is not current: it would load
// without its textures. A layer that names none (built with its images embedded) is complete,
// and so is one the header cannot be read of (the format check answers for that).
func variantTexturesPresent(root *store.Root, path string) bool {
	names, err := texcompress.ExternalImages(path)
	if err != nil {
		return true
	}
	depot := variantTextureDepot(root)
	for _, name := range names {
		if !depot.Has(name) {
			return false
		}
	}
	return true
}

// resolveVariantTextureFile resolves name to the full path of one depot image, saying whether
// it is a name the depot can hold (texcompress.IsDepotName), so no request reaches another
// file. The GET route and the bundle route both resolve a name through it.
func resolveVariantTextureFile(root *store.Root, name string) (string, bool) {
	if !texcompress.IsDepotName(name) {
		return "", false
	}
	return filepath.Join(variantTexturesDir(root), name), true
}

// handleVariantTexture answers GET /api/variant-textures/{file} with one depot image. The
// viewer reads the images through the bundle route (`variant-textures/<name>`), as it does the
// library GLBs; this route is the single-file counterpart every library has. A name stands for
// one exact content, so the answer is cacheable for good: a layer that needs another image
// names another file.
func (h serverHandlers) handleVariantTexture(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	full, ok := resolveVariantTextureFile(h.root, name)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "variant_texture_not_available", "file": name})
		return
	}
	f, err := os.Open(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "variant_texture_not_available", "file": name})
			return
		}
		slog.Error("open variant texture", "file", name, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", texcompress.MimeKTX2)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, name, time.Time{}, f)
}
