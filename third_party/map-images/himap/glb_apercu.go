// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

// Package himap — glb_apercu.go (LOCAL-CHANGE (infinite-theater-3d)): the preview GLB of a mesh,
// its geometry and one flat colour per material, with no image.
//
// A layered material draws a mix of pictures, but its first layer already says what the surface
// looks like from afar: a colour layer is its tint times its picture, a gradient layer its
// middle colour. The preview writes that single colour as the material's `extras.teinte` (the
// field a Forge object's flat tint already uses, drawn by the viewer as a tinted copy of its
// family material) and its base colour factor, and writes no layer and no picture. It is the
// same document as EcritGLB's (same nodes, meshes, accessors, materials in the same order), so a
// viewer that poses it and then the full file finds the same geometry and the same collision.
package himap

import (
	"image"
	"io"
)

// EcritGLBApercu writes the preview of `m`: EcritGLB's geometry and materials without any image.
// `m` is only read: the full file can be written from it afterwards.
func EcritGLBApercu(w io.Writer, m *MaillageMonde, generateur string, extras map[string]any) error {
	doc, bin, err := documentGLBAvec(m, generateur, extras, true)
	if err != nil {
		return err
	}
	return termineGLB(w, doc, bin, racinesGLB(doc.Nodes))
}

// appliqueTeinteApercu paints `g` with the one flat colour its first readable layer gives. A
// material without layers (a hard surface, a cut, an emitter), or whose layers' pictures were not
// read, keeps the grey of an unpainted material and no tint: the viewer then draws its family's
// neutral colour. Only the layers the full writer would write are looked at (an opaque material,
// a layer whose bitmap was read), so the preview paints a material exactly when the full file
// gives it layers.
func appliqueTeinteApercu(g *gltfMaterial, mat Materiau, textures map[uint32]Texture) {
	if mat.Couches == nil || !mat.Opaque() {
		return
	}
	for _, k := range mat.Couches.Couches {
		t, lue := textures[k.Bitmap]
		if !lue {
			continue
		}
		couleur := k.Milieu
		if k.Sorte != CoucheDegrade {
			// The picture is already in memory (the collection decoded it): the mean reads a grid
			// of its pixels, it decodes and encodes nothing.
			moyenne := couleurMoyenneApercu(t.Image)
			for i := range couleur {
				couleur[i] = k.Teinte[i] * moyenne[i]
			}
		}
		g.PBR.BaseColorFactor = [4]float32{couleur[0], couleur[1], couleur[2], 1}
		g.PBR.RoughnessFactor, g.PBR.MetallicFactor = 1, 0
		g.Extras["teinte"] = couleur
		return
	}
}

// apercuGrille is the most samples a side of the mean's grid has: a picture is read on at most
// 64 x 64 pixels, whatever its size.
const apercuGrille = 64

// echantillonsApercu is the number of pixels couleurMoyenneApercu reads in `img`.
func echantillonsApercu(img *image.NRGBA) int {
	b := img.Bounds()
	return len(pasApercu(b.Dx())) * len(pasApercu(b.Dy()))
}

// pasApercu lists the offsets sampled along a side of `n` pixels: all of them up to apercuGrille,
// else apercuGrille evenly spaced ones.
func pasApercu(n int) []int {
	if n <= 0 {
		return nil
	}
	k := min(n, apercuGrille)
	out := make([]int, k)
	for i := range out {
		out[i] = i * n / k
	}
	return out
}

// couleurMoyenneApercu is the mean colour (terrain_melange_bake.go walks every pixel; this one
// reads a bounded grid) of a colour picture in linear light (the colour
// factors of a glTF material are linear): the picture is read on a grid of at most 64 x 64
// pixels, each converted from sRGB before the mean, as light adds up linearly. A picture with no
// pixel reads as white, the neutral of a product by a tint.
func couleurMoyenneApercu(img *image.NRGBA) [3]float32 {
	if img == nil {
		return [3]float32{1, 1, 1}
	}
	b := img.Bounds()
	xs, ys := pasApercu(b.Dx()), pasApercu(b.Dy())
	if len(xs) == 0 || len(ys) == 0 {
		return [3]float32{1, 1, 1}
	}
	var somme [3]float64
	for _, y := range ys {
		for _, x := range xs {
			p := img.Pix[img.PixOffset(b.Min.X+x, b.Min.Y+y):]
			for c := 0; c < 3; c++ {
				somme[c] += float64(srgbVersLineaire(p[c]))
			}
		}
	}
	n := float64(len(xs) * len(ys))
	return [3]float32{float32(somme[0] / n), float32(somme[1] / n), float32(somme[2] / n)}
}
