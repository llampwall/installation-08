// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package himap

import (
	"bytes"
	"image"
	"math"
	"reflect"
	"testing"
)

// apercuMaillage builds a mesh whose four materials cover the preview's colour rules: a colour
// layer on a two-pixel picture (red, blue), a gradient layer, a hard surface (no readable colour)
// and a translucent blend. The first picture is also read by the full writer, so the test can
// compare both writes of the SAME mesh.
func apercuMaillage() *MaillageMonde {
	couleur := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	copy(couleur.Pix, []uint8{255, 0, 0, 255, 0, 0, 255, 255})
	return &MaillageMonde{
		Structure: GroupeMaillage{
			Sommets: []float32{0, 0, 0, 1, 0, 0, 0, 1, 0, 1, 1, 0},
			UV:      [NJeuxUV][]float32{{0, 0, 1, 0, 0, 1, 1, 1}, {}, {0, 0, 1, 0, 0, 1, 1, 1}},
			Indices: map[uint32][]uint32{0xA: {0, 1, 2}, 0xB: {1, 2, 3}, 0xC: {0, 1, 3}, 0xD: {0, 2, 3}},
		},
		Materiaux: map[uint32]Materiau{
			0xA: {ID: 0xA, Couches: &Couches{JeuUV: jeuUVNiveau, Couches: []Couche{
				{Sorte: CoucheCouleur, Bitmap: 0xA1, Teinte: [3]float32{0.5, 1, 1}, Opacite: 1},
			}}},
			0xB: {ID: 0xB, Couches: &Couches{JeuUV: jeuUVNiveau, Couches: []Couche{
				{Sorte: CoucheDegrade, Bitmap: 0xB1, Haut: [3]float32{1, 1, 1}, Milieu: [3]float32{0.2, 0.3, 0.4}, Bas: [3]float32{0, 0, 0}, Opacite: 1},
			}}},
			0xC: {ID: 0xC, Surface: &SurfaceDure{MasqueA: 0xC1}},
			0xD: {ID: 0xD, Melange: MelangeAlpha},
		},
		TexturesCouches: map[uint32]Texture{
			0xA1: {Image: couleur},
			0xB1: {Image: couleur},
			0xC1: {Image: couleur},
		},
	}
}

func materielDe(t *testing.T, doc *gltfDoc, id uint32) gltfMaterial {
	t.Helper()
	for _, m := range doc.Materials {
		if m.Extras["id"] == float64(id) || m.Extras["id"] == id {
			return m
		}
	}
	t.Fatalf("material %x absent from %d materials", id, len(doc.Materials))
	return gltfMaterial{}
}

// TestEcritGLBApercu: the preview carries the full file's geometry, materials and node layout, no
// image and no texture, and paints each layered material with one flat colour: the first layer's
// tint times its picture's mean colour (linear), or the gradient's middle. A material with no
// readable colour keeps the plain grey of an unpainted one.
func TestEcritGLBApercu(t *testing.T) {
	m := apercuMaillage()

	// The preview is written first, then the full file from the same mesh: both must be whole.
	var apercu, complet bytes.Buffer
	if err := EcritGLBApercu(&apercu, m, "test", map[string]any{"preview": true}); err != nil {
		t.Fatalf("preview: %v", err)
	}
	if err := EcritGLB(&complet, m, "test", nil); err != nil {
		t.Fatalf("full file after the preview: %v", err)
	}
	pd, pbin := litGLB(t, apercu.Bytes())
	fd, fbin := litGLB(t, complet.Bytes())

	if len(pd.Images) != 0 || len(pd.Textures) != 0 {
		t.Fatalf("preview holds %d images and %d textures, want none", len(pd.Images), len(pd.Textures))
	}
	if len(fd.Images) == 0 {
		t.Fatal("the full file lost its images after a preview write from the same mesh")
	}
	if pd.Asset.Extras["preview"] != true {
		t.Fatalf("asset extras %v lost the caller's marker", pd.Asset.Extras)
	}

	// Same geometry: accessors, meshes, nodes, and the positions' bytes.
	if !reflect.DeepEqual(pd.Accessors[:1], fd.Accessors[:1]) || !reflect.DeepEqual(pd.Meshes, fd.Meshes) || !reflect.DeepEqual(pd.Nodes, fd.Nodes) {
		t.Fatalf("preview geometry differs from the full file's:\n%+v\n%+v", pd.Meshes, fd.Meshes)
	}
	if !bytes.Equal(pbin[:4*3*4], fbin[:4*3*4]) {
		t.Fatal("preview positions differ from the full file's")
	}
	if len(pd.Materials) != len(fd.Materials) {
		t.Fatalf("%d materials, want the full file's %d (a primitive's material index must match)", len(pd.Materials), len(fd.Materials))
	}

	near := func(got, want [3]float32) bool {
		for i := range got {
			if math.Abs(float64(got[i]-want[i])) > 1e-4 {
				return false
			}
		}
		return true
	}
	// Colour layer: tint (0.5, 1, 1) times the mean of red and blue in LINEAR light (0.5, 0, 0.5).
	a := materielDe(t, &pd, 0xA)
	if _, layered := a.Extras["couches"]; layered || a.PBR.BaseColorTexture != nil {
		t.Fatalf("colour-layer material still carries layers or a texture: %+v", a)
	}
	want := [3]float32{0.25, 0, 0.5}
	got, _ := a.Extras["teinte"].([]any)
	if len(got) != 3 || !near([3]float32{float32(got[0].(float64)), float32(got[1].(float64)), float32(got[2].(float64))}, want) {
		t.Fatalf("colour-layer tint %v, want %v", a.Extras["teinte"], want)
	}
	if !near([3]float32{a.PBR.BaseColorFactor[0], a.PBR.BaseColorFactor[1], a.PBR.BaseColorFactor[2]}, want) || a.PBR.BaseColorFactor[3] != 1 {
		t.Fatalf("colour-layer base colour factor %v, want %v", a.PBR.BaseColorFactor, want)
	}
	// Gradient layer: its middle colour, no picture read.
	b := materielDe(t, &pd, 0xB)
	if !near([3]float32{b.PBR.BaseColorFactor[0], b.PBR.BaseColorFactor[1], b.PBR.BaseColorFactor[2]}, [3]float32{0.2, 0.3, 0.4}) {
		t.Fatalf("gradient material base colour factor %v, want its middle colour", b.PBR.BaseColorFactor)
	}
	// Hard surface: no colour without cooking its masks, so the unpainted grey and no tint.
	c := materielDe(t, &pd, 0xC)
	if _, tinted := c.Extras["teinte"]; tinted || c.PBR.BaseColorTexture != nil || c.PBR.BaseColorFactor != [4]float32{0.7, 0.7, 0.7, 1} {
		t.Fatalf("hard-surface material %+v, want the neutral grey and no tint", c)
	}
	// Collision and drawing families read these, not the pictures: blend and shader stay.
	d := materielDe(t, &pd, 0xD)
	if d.AlphaMode != "BLEND" {
		t.Fatalf("translucent material is %s, want BLEND as in the full file", d.AlphaMode)
	}
	// The full file still has its layers (the preview write did not consume the mesh).
	if fa := materielDe(t, &fd, 0xA); fa.Extras["couches"] == nil {
		t.Fatal("full file lost the layered material's layers")
	}
}

// TestCouleurMoyenneLineaire: the mean is taken in linear light over a bounded grid of samples.
func TestCouleurMoyenneLineaire(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 255, 255, 255, 255
	}
	if got := couleurMoyenneApercu(img); got != [3]float32{1, 1, 1} {
		t.Fatalf("white mean %v, want 1 1 1", got)
	}
	// Half black, half white (sRGB): linear mean 0.5, not the sRGB mean (128 -> 0.2158).
	img = image.NewNRGBA(image.Rect(0, 0, 2, 1))
	copy(img.Pix, []uint8{0, 0, 0, 255, 255, 255, 255, 255})
	if got := couleurMoyenneApercu(img); math.Abs(float64(got[0])-0.5) > 1e-4 {
		t.Fatalf("black and white mean %v, want 0.5", got)
	}
	// A large picture is sampled on a grid, never walked pixel by pixel.
	large := image.NewNRGBA(image.Rect(0, 0, 4096, 4096))
	if n := echantillonsApercu(large); n > 64*64 {
		t.Fatalf("%d samples on a 4096 x 4096 picture, want at most %d", n, 64*64)
	}
}
