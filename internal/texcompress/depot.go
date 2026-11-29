// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package texcompress

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/llampwall/infinite-theater-3d/internal/basisu"
)

// EncoderRevision is part of every depot name. Bump it when the KTX2 an unchanged source image
// encodes to changes without the settings changing (the encoder library, blockAligned): the
// names then change with it and the old files are never served again. A change to Preset needs
// no bump, the settings are in the name.
const EncoderRevision = 1

// Depot holds KTX2 images outside the GLBs that name them, one file per name, so a texture
// that several layers share is encoded once and stored once. A name stands for the exact
// bytes: Has answering true means those bytes are there, whole.
type Depot interface {
	// Has says whether the depot holds `name`.
	Has(name string) bool
	// Put stores `data` under `name` unless the depot already holds it; the file appears whole
	// or not at all, and a Put of a name another caller is putting at the same time succeeds.
	Put(name string, data []byte) error
}

// depotNamePattern is the only names a depot holds: texture-<32 hex>.ktx2.
var depotNamePattern = regexp.MustCompile(`^texture-[0-9a-f]{32}\.ktx2$`)

// IsDepotName says whether `name` is a name TextureName can produce (so a route can refuse any
// other path before it reaches the disk).
func IsDepotName(name string) bool { return depotNamePattern.MatchString(name) }

// TextureName is the depot name of the KTX2 image the pass makes from the source image `src`
// (PNG or JPEG bytes as the writer produced them) of class `c` with encoder settings `o`. The
// name is derived from the source, not from the encoded bytes, so a depot that holds it saves
// the encoding itself: same source, same class, same settings and same EncoderRevision encode
// to the same bytes. Standard and High builds share a name only for an image the two read at
// the same size, since their sources then are the same bytes.
func TextureName(src []byte, c Class, o basisu.Options) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "it3d-ktx2:%d:%s:%+v:", EncoderRevision, c, o)
	_, _ = h.Write(src)
	return "texture-" + hex.EncodeToString(h.Sum(nil))[:32] + ".ktx2"
}

// DirDepot is a Depot that is a directory.
type DirDepot struct{ Dir string }

// Has implements Depot: the name is a non-empty regular file of the directory.
func (d DirDepot) Has(name string) bool {
	if !IsDepotName(name) {
		return false
	}
	st, err := os.Stat(filepath.Join(d.Dir, name))
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// Put implements Depot. The data is written under a temporary name of its own, so two builds
// never share a half-written file, then renamed to `name`; a rename that fails because the
// name appeared meanwhile (Windows does not replace a file a reader holds open) is a success,
// the file there being the same bytes.
func (d DirDepot) Put(name string, data []byte) error {
	if !IsDepotName(name) {
		return fmt.Errorf("texcompress: %q is not a depot name", name)
	}
	if d.Has(name) {
		return nil
	}
	if err := os.MkdirAll(d.Dir, 0o755); err != nil {
		return fmt.Errorf("texcompress: depot directory: %w", err)
	}
	tmp, err := os.CreateTemp(d.Dir, name+".*.tmp")
	if err != nil {
		return fmt.Errorf("texcompress: depot: %w", err)
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("texcompress: depot %s: %w", name, err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(d.Dir, name)); err != nil {
		_ = os.Remove(tmp.Name())
		if d.Has(name) {
			return nil
		}
		return fmt.Errorf("texcompress: depot %s: %w", name, err)
	}
	return nil
}

// ExternalImages lists the uri of each image of the GLB at path that is kept outside it (the
// images of a layer built with a Depot), in image order: a header-only read, the binary chunk
// is never read.
func ExternalImages(path string) ([]string, error) {
	f, err := os.Open(path) //nolint:gosec // cache path, set by the caller
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	g, err := openGLB(f, info.Size())
	if err != nil {
		return nil, err
	}
	var names []string
	images, _ := g.doc["images"].([]any)
	for _, iv := range images {
		im, _ := iv.(map[string]any)
		if uri, ok := im["uri"].(string); ok {
			names = append(names, uri)
		}
	}
	return names, nil
}
