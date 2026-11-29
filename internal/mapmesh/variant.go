// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package mapmesh

// variant.go ports LevelUp's internal/mapmesh/variante.go (AGPL-3.0, JGtm): a map variant's
// object layer, the crates, cover and accessories a `.mvar` places that neither the map's own
// structure nor its scenario do. A native map ships with its own variant; a Forge map has only
// this layer on its canvas. Same MaillageMonde, same writer (himap.EcritGLB) as the map mesh,
// without a sun or lighting: those are the map's own (see mapmesh.go, sky.go). Its objects are
// shared models placed by transform (himap.PosesVariante): each model is written once.

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/llampwall/infinite-theater-3d/internal/texcompress"

	"github.com/JGtm/halo-infinite-files-reader/mapvar"
	"github.com/JGtm/halo-infinite-map-images/himap"
)

// VariantTarget is a map variant's object layer to build.
type VariantTarget struct {
	// DebugObjects includes Forge object identities in node names.
	DebugObjects bool
	// Key identifies the variant (its map_id, or the installed map's own key), published in the
	// GLB.
	Key string
	// Module is the `.module` that carries the variant's rendered geometry: the installed map's
	// own module, or its Forge canvas.
	Module string
	// Objects are the variant's placed objects (mapvar.Parse).
	Objects []mapvar.Object
	// Styles are the variant's style layers (mapvar.Parse), resolved against ForgeMaterials for
	// material tints.
	Styles map[int32][]mapvar.StyleLayer
	// StyleGrimes are the variant's style grimes (mapvar.Parse), resolved with Styles against
	// ForgeMaterials into the styles that repaint the objects' layered materials.
	StyleGrimes map[int32]mapvar.StyleGrime
	// ForgeMaterials is a reference catalog of Forge material tints (JSON), resolved by the
	// caller (embedded default or a --forge-materials override); nil skips tinting (objects come
	// out in their default material color).
	ForgeMaterials []byte
	// ForgeObjects is a reference catalog of Forge object visibility (JSON), resolved by the
	// caller; nil keeps every placed object visible, including Forge's own editor-only markers.
	ForgeObjects []byte
	// Mode is the match's game variant name ("Ranked:Slayer"): the layer holds the objects that
	// mode creates (ModeFilters). Empty builds the layer of a match without a known mode.
	Mode string
	// TextureCaps is the build's texture read sizes (himap.TextureCaps); zero is the standard
	// caps (himap.CapsStandard), today's output.
	TextureCaps himap.TextureCaps
	// Textures is the image format of the written GLB (see Target.Textures).
	Textures texcompress.Format
	// Preview is the path of the layer's preview GLB (PreviewPath): the same geometry with one
	// flat colour per material and no image, written from the same read of the game before the
	// full file's images are encoded, so a viewer can show the layer while they are. Empty writes
	// none. It lives only while the full file is being built: the caller removes it.
	Preview string
}

// BuildVariant writes the variant's object-layer GLB to `path`, built in-process from the local
// game installation and `t`'s parsed `.mvar` objects. `announce` (nil accepted) receives each
// step at its start.
func BuildVariant(ctx context.Context, gameRoot string, t VariantTarget, path, generator string, announce func(Step)) (Summary, error) {
	if announce == nil {
		announce = func(Step) {}
	}
	prog := progressOf(ctx, t.Textures == texcompress.FormatKTX2)
	// note announces a step and reports it as progress (the runner's reporter, nil-safe).
	note := func(s Step) {
		announce(s)
		prog.stage(s)
	}
	note(StepStyles)
	tints, err := forgeTints(t.ForgeMaterials, t.Styles)
	if err != nil {
		return Summary{}, err
	}
	styles, err := forgeStyles(t.ForgeMaterials, t.Styles, t.StyleGrimes)
	if err != nil {
		return Summary{}, err
	}
	invisible, err := forgeInvisible(t.ForgeObjects)
	if err != nil {
		return Summary{}, err
	}
	note(StepGeometry)
	if prog.rep != nil {
		prog.rep.Report(0.05, string(StepGeometry))
	}
	opts := himap.OptionsVariante{
		RacineDeploy: gameRoot, CheminModule: t.Module, Objets: t.Objects, Teintes: tints, Invisibles: invisible,
		StylesForge: styles, Filtres: ModeFilters(t.Mode), TextureCaps: t.TextureCaps,
	}
	if t.ForgeMaterials != nil {
		// The game's own Forge palette resolves every style swatch; the catalog only fills the
		// swatches it does not name (it is a lossy export of that palette).
		opts.StylesMvar, opts.SaletesMvar, opts.CatalogueForge = t.Styles, t.StyleGrimes, t.ForgeMaterials
	}
	m, bilan, err := himap.CollecteMaillageVariante(ctx, opts)
	if err != nil {
		return Summary{}, err
	}
	if t.DebugObjects && m.Poses != nil {
		m.Poses.DebugObjects = t.Objects
	}
	note(StepWriting)
	extras := map[string]any{"mapId": t.Key, "module": filepath.Base(t.Module), "objects": bilan.Poses}
	for k, v := range commonExtras() {
		extras[k] = v
	}
	extras[VariantRevisionKey] = VariantRevision
	// Read before writing, so the texture pass does not keep the collected layer alive.
	placed, unique := m.Poses.Triangles()
	models := len(m.Poses.Geometries)
	n, err := writeLayerGLB(ctx, path, t.Preview, t.Key, t.Textures, prog,
		func(w io.Writer) error { return himap.EcritGLBApercu(w, m, generator, previewExtras(extras)) },
		func(w io.Writer) error { return himap.EcritGLB(w, m, generator, extras) })
	if err != nil {
		return Summary{}, err
	}
	s := Summary{Triangles: placed, Bytes: n}
	slog.InfoContext(ctx, "variant object layer written", "mapId", t.Key, "objects", bilan.Poses,
		"triangles", placed, "uniqueTriangles", unique, "models", models,
		"bytes", n, "file", filepath.Base(path))
	return s, nil
}

// forgeTints resolves the Forge material tints catalog (see VariantTarget.ForgeMaterials); nil
// data skips tinting (nil, nil).
func forgeTints(data []byte, styles map[int32][]mapvar.StyleLayer) (map[int32]himap.TeinteForge, error) {
	if data == nil {
		return nil, nil
	}
	return himap.LitMateriauxForge(data, styles)
}

// forgeStyles resolves the variant's Forge styles (layers and grime) in the Forge material
// catalog, for its objects' layered materials; nil data skips them (nil, nil).
func forgeStyles(data []byte, styles map[int32][]mapvar.StyleLayer, grimes map[int32]mapvar.StyleGrime) (map[int32]*himap.StyleForge, error) {
	if data == nil {
		return nil, nil
	}
	return himap.LitStylesForge(data, styles, grimes)
}

// forgeInvisible resolves the Forge object visibility catalog (see VariantTarget.ForgeObjects);
// nil data keeps every object visible (nil, nil).
func forgeInvisible(data []byte) (map[himap.CleObjetVariante]bool, error) {
	if data == nil {
		return nil, nil
	}
	return ForgeHiddenObjects(data)
}

// PreviewKey is the asset extra that marks a preview GLB (VariantTarget.Preview).
const PreviewKey = "preview"

// PreviewPath is the preview GLB's path for the layer file at `path`: `variant.glb` gives
// `variant.preview.glb`, beside it, so both follow the same folder, quality and life.
func PreviewPath(path string) string {
	return strings.TrimSuffix(path, ".glb") + ".preview.glb"
}

// previewExtras is a copy of the full file's asset extras marked as a preview.
func previewExtras(extras map[string]any) map[string]any {
	out := make(map[string]any, len(extras)+1)
	for k, v := range extras {
		out[k] = v
	}
	out[PreviewKey] = true
	return out
}

// writeLayerGLB writes a variant layer: its preview first (`previewPath`, when not empty), then
// the full file (writeGLB). Both come from the one collected mesh the closures hold, so the game
// is read once. The preview is best effort: when it cannot be written it is logged and dropped,
// and the full build goes on. Only a cancelled build stops here.
func writeLayerGLB(ctx context.Context, path, previewPath, key string, format texcompress.Format, prog progress, writePreview, write func(io.Writer) error) (int64, error) {
	if previewPath != "" {
		if err := writePreviewGLB(ctx, previewPath, key, writePreview); err != nil {
			slog.WarnContext(ctx, "variant preview not written", "mapId", key, "file", filepath.Base(previewPath), "err", err)
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
	}
	return writeGLB(ctx, path, key, format, prog, write)
}

// writePreviewGLB writes a preview GLB to `path` through the same intermediates as writeGLB
// without its image pass: the writer's document goes to `path + ".src"`, its geometry is encoded
// into `path`. A failure leaves no file at `path`.
func writePreviewGLB(ctx context.Context, path, key string, write func(io.Writer) error) error {
	src := path + ".src"
	defer func() { _ = os.Remove(src) }()
	if _, err := writeFile(src, write); err != nil {
		return err
	}
	if _, err := compressGeometry(ctx, src, path, key, nil); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}
