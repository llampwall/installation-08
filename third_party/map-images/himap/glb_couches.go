// Package himap — glb_couches.go : les couches des shaders de niveau dans le GLB.
//
// glTF ne sait pas empiler des couches sous un masque : le materiau porte en `extras.couches`
// de quoi le faire (index de textures du document, transformation, teintes LINEAIRES, mode de
// melange, opacite), et un lecteur qui le connait compose la couleur lui-meme :
//
//	couleur = couche 1 ; puis, pour k = 2..4 : couleur = melange(couleur, couche k, poids k)
//	poids 2, 3, 4 = R, V, B de l'image du masque macro (ses canaux V, B, A d'origine) x opacite
//	(LOCAL-CHANGE (infinite-theater-3d): a layer with `rang` r takes the weight of template
//	layer r + 1 and its height blend index, whatever its position in `couches`)
//	couche couleur = carte (sRGB) x teinte ; couche degrade = haut / milieu / bas selon le
//	rouge de son image (0 : bas, 0,5 : milieu, 1 : haut ; LOCAL-CHANGE (infinite-theater-3d):
//	corrected to Ekur's ColorMixer, the text said 0 : haut)
//	relief : `normale` (image tangente, X, Y, Z en R, V, B, convention DirectX : V vers le bas
//	de l'image), melangee de couche en couche avec les memes poids ; occlusion = vert de
//	l'image `controle` (1 sans controle), multipliee a la couleur
//	matiere : rugosite = bleu de l'image `controle` ; metal = son rouge pour une couche
//	`couleur` (0 pour un degrade, dont le rouge est le degrade)
//
// Image d'une carte de controle (rugosite, occlusion, hauteur, metal ou degrade en R, V, B, A
// d'origine) : R = l'alpha d'origine (ou le ROUGE d'origine pour une couche degrade dont
// l'indiceRouge est pose, les shaders de vegetation), V = l'occlusion, B = la rugosite ; la
// hauteur est dans l'alpha quand les parametres de hauteur sont declares. Une couche `rohg` pointe la meme image en `texture` et en `controle`.
//
// Masque macro sur `TEXCOORD_1`, couches sur le jeu `jeuCouches` (`TEXCOORD_2` pour un shader de
// niveau, `TEXCOORD_0` pour un diffus). LOCAL-CHANGE (infinite-theater-3d): a layer's
// `normaleMacro` / `controleMacro` lays its normal / control map on the mask's set, and
// `decoupeMasque` takes the cutout's alpha from the mask's alpha (Forge style materials,
// couches_style.go). Pour un lecteur generique, la
// couleur de base est la premiere couche seule : sa carte et sa teinte, ou le milieu de son
// degrade.
package himap

// LOCAL-CHANGE: user-visible strings translated to English.

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
)

const (
	qualiteJPEG   = 85
	jeuUVMacro    = 1
	mimeJPEG      = "image/jpeg"
	mimePNG       = "image/png"
	sorteCouleurG = "couleur"
	sorteDegradeG = "degrade"
)

// roleImage : ce qu'une image tire d'un bitmap.
type roleImage int

const (
	imageCouleur       roleImage = iota // RVB tel quel, sRGB
	imageControle                       // alpha, V, R ranges en R, V, B (format a un canal : R, 1, 0,6)
	imageControleRouge                  // R, V, B tels quels : le rouge porte le degrade, pas l'alpha
	imageNormale                        // R, V tels quels, B = Z reconstruit
	imageMacro                          // canaux V, B, A ranges en R, V, B
	imageControleHauteur
	imageMacroHauteur
	// imageASG (LOCAL-CHANGE (infinite-theater-3d)): a Forge ASG texture read as a control map:
	// its red (ambient occlusion) in green, a middle roughness in blue, no metal.
	imageASG
	// imageEmissionAlpha (LOCAL-CHANGE (infinite-theater-3d)): a see-through emitter's picture,
	// its RGB times its alpha (what an additive blend adds), sRGB.
	imageEmissionAlpha
)

// pasDeTexture : index de texture d'une carte absente dans `extras.couches`.
const pasDeTexture = -1

type cleImage struct {
	bitmap uint32
	role   roleImage
}

// descImage est l'ecriture d'une image de couche : sa description de couche, l'index de texture de
// sa couleur et, pour une decoupe, l'index de sa carte de decoupe (un de ses canaux, role imageSans).
type descImage struct {
	couche    map[string]any
	tex       int
	masqueTex int
}

// couchesGLB accumule les images de couche d'un export.
type couchesGLB struct {
	images map[cleImage]int
	// styles (LOCAL-CHANGE (infinite-theater-3d)): the composed masks of Forge style materials.
	styles map[MasqueStyle]int
	// decoupees (LOCAL-CHANGE (infinite-theater-3d)): the color images with a cut's alpha
	// (couleurMasque), written once per (layer bitmap, cut): the materials a Forge style repaints
	// share them.
	decoupees map[cleDecoupee]int
}

// cleDecoupee (LOCAL-CHANGE (infinite-theater-3d)): a layer's color bitmap and the cut laid on it.
type cleDecoupee struct {
	couleur uint32
	decoupe Decoupe
}

// applique ajoute a g les couches c. Une couche dont la texture n'a pas ete lue est omise ;
// sans aucune couche lisible, g reste inchange. Quand le materiau porte une decoupe, l'alpha de
// son masque est ecrit dans l'image de couleur de base : le lecteur applique un alpha test sur
// cette image au lieu de changer de materiau MASK.
func (cg *couchesGLB) applique(doc *gltfDoc, bin *tamponGLB, g *gltfMaterial, c *Couches, textures *tableTextures, d decoupeCouches) error {
	if cg.images == nil {
		cg.images = map[cleImage]int{}
	}
	var descs []descImage
	if len(c.Couches) == 0 {
		return nil
	}
	// LOCAL-CHANGE (infinite-theater-3d): a Forge style material's cut (the ASG alpha) lives on
	// UV1 with its masks: it goes in the composed mask's alpha (`decoupeMasque`), not in a copy
	// of the first layer's color, which repeats on the layers' coordinates.
	decoupeMasque := false
	if dp, ok := d.(decoupePose); ok && c.Style != nil && dp.decoupe.AlphaSeul {
		decoupeMasque, d = true, sansDecoupe{}
	}
	for _, k := range c.Couches {
		if !textures.Has(k.Bitmap) {
			continue
		}
		desc, err := cg.couche(doc, bin, k, textures, d, len(descs) == 0)
		if err != nil {
			return err
		}
		if len(descs) == 0 {
			baseGenerique(g, k, desc.tex, c.JeuUV)
		}
		// LOCAL-CHANGE (infinite-theater-3d): a layer after a skipped one keeps its template rank
		// (mask channel and height blend index), written only when it differs from its position.
		if k.Rang > len(descs) {
			desc.couche["rang"] = k.Rang
		}
		descs = append(descs, desc)
	}
	if len(descs) == 0 {
		return nil
	}
	roleMasque := imageMacro
	if c.Couches[0].Hauteur != nil && c.Couches[0].Controle != 0 {
		roleMasque = imageMacroHauteur
	}
	masqueMacro, err := cg.texture(doc, bin, cleImage{c.Masque, roleMasque}, textures)
	if err != nil {
		return err
	}
	// LOCAL-CHANGE (infinite-theater-3d): a Forge style material's mask is composed from its own
	// textures, on the layers' coordinates (couches_style.go).
	if c.Style != nil {
		ms := *c.Style
		ms.Decoupe = decoupeMasque
		if masqueMacro, err = cg.masqueStyle(doc, bin, ms, textures); err != nil {
			return err
		}
	}
	// La couleur de base porte la decoupe : les vues qui lisaient l'image d'origine lisent la
	// copie avec masque (les images du tampon ne sont jamais reecrites, uniquement ajoutees).
	first := descs[0]
	if first.masqueTex >= 0 {
		first.couche["texture"] = first.masqueTex
		g.PBR.BaseColorTexture = &gltfTextureInfo{Index: first.masqueTex, TexCoord: c.JeuUV, Extensions: map[string]any{
			extTextureTransform: map[string]any{"offset": c.Couches[0].Transfo.Decalage, "scale": c.Couches[0].Transfo.Echelle},
		}}
	}
	couches := make([]map[string]any, len(descs))
	for i, desc := range descs {
		couches[i] = desc.couche
	}
	extra := map[string]any{"masque": masqueMacro, "couches": couches,
		"jeuMasque": jeuUVMacro, "jeuCouches": c.JeuUV}
	if decoupeMasque && masqueMacro != pasDeTexture {
		extra["decoupeMasque"] = true
	}
	g.Extras["couches"] = extra
	return nil
}

// couche ecrit les images d'une couche et rend sa description. Pour une premiere couche a decoupe,
// elle ecrit aussi la copie de son image de couleur avec l'alpha du masque (un canal du masque,
// ecrit une fois) dans `masqueTex` ; l'index de texture de la couleur reste celui de l'image
// d'origine, que le lecteur remplacera quand la decoupe est posee.
func (cg *couchesGLB) couche(doc *gltfDoc, bin *tamponGLB, k Couche, textures *tableTextures, d decoupeCouches, premier bool) (descImage, error) {
	role, sorte, roleControle := imageCouleur, sorteCouleurG, imageControle
	if k.Sorte == CoucheDegrade {
		sorte = sorteDegradeG
		role = imageControle
		if k.IndiceRouge {
			role, roleControle = imageControleRouge, imageControleRouge
		}
	}
	if k.Hauteur != nil && k.Controle != 0 && !k.IndiceRouge {
		roleControle = imageControleHauteur
		if k.Sorte == CoucheDegrade {
			role = imageControleHauteur
		}
	}
	if k.ControleASG { // LOCAL-CHANGE (infinite-theater-3d)
		roleControle = imageASG
	}
	tex, err := cg.texture(doc, bin, cleImage{k.Bitmap, role}, textures)
	if err != nil {
		return descImage{}, err
	}
	normale, err := cg.texture(doc, bin, cleImage{k.Normale, imageNormale}, textures)
	if err != nil {
		return descImage{}, err
	}
	controle, err := cg.texture(doc, bin, cleImage{k.Controle, roleControle}, textures)
	if err != nil {
		return descImage{}, err
	}
	out := map[string]any{
		"sorte": sorte, "texture": tex, "echelle": k.Transfo.Echelle, "decalage": k.Transfo.Decalage,
		"teinte": k.Teinte, "haut": k.Haut, "milieu": k.Milieu, "bas": k.Bas,
		"melange": k.Melange, "opacite": k.Opacite,
		"normale": normale, "echelleNormale": k.TransfoNormale.Echelle, "decalageNormale": k.TransfoNormale.Decalage,
		"intensiteNormale": k.IntensiteNormale, "melangeNormale": k.MelangeNormale,
		"controle": controle, "echelleControle": k.TransfoControle.Echelle, "decalageControle": k.TransfoControle.Decalage,
	}
	if k.Hauteur != nil {
		out["hauteur"] = []float32{k.Hauteur.Echelle, k.Hauteur.Plage, k.Hauteur.Accumulation}
	}
	// LOCAL-CHANGE (infinite-theater-3d): a Forge material's own normal and ASG are read on the
	// mask's coordinates (UV1), not the layer's.
	if k.NormaleObjet && normale != pasDeTexture {
		out["normaleMacro"] = true
	}
	if k.ControleASG && controle != pasDeTexture {
		out["controleMacro"] = true
	}
	if k.Matiere != nil {
		out["matiere"] = []float32{k.Matiere.Blanc, k.Matiere.Noir, k.Matiere.Metal}
	}
	masqueTex := pasDeTexture
	if premier {
		if dp, ok := d.(decoupePose); ok {
			cle := cleDecoupee{k.Bitmap, *dp.decoupe}
			if t, deja := cg.decoupees[cle]; deja {
				masqueTex = t
			} else {
				masqueTex = couleurMasque(doc, bin, textures, k, dp)
				if cg.decoupees == nil {
					cg.decoupees = map[cleDecoupee]int{}
				}
				cg.decoupees[cle] = masqueTex
			}
		}
	}
	return descImage{couche: out, tex: tex, masqueTex: masqueTex}, nil
}

// baseGenerique : la couleur de base glTF d'un materiau en couches, sa premiere couche seule.
func baseGenerique(g *gltfMaterial, k Couche, tex, jeu int) {
	if k.Sorte == CoucheDegrade {
		g.PBR.BaseColorFactor = [4]float32{k.Milieu[0], k.Milieu[1], k.Milieu[2], 1}
		return
	}
	g.PBR.BaseColorFactor = [4]float32{k.Teinte[0], k.Teinte[1], k.Teinte[2], 1}
	g.PBR.BaseColorTexture = &gltfTextureInfo{Index: tex, TexCoord: jeu, Extensions: map[string]any{
		extTextureTransform: map[string]any{"offset": k.Transfo.Decalage, "scale": k.Transfo.Echelle},
	}}
}

// texture rend l'index de texture glTF de (bitmap, role), en ecrivant l'image la premiere fois ;
// pasDeTexture pour un bitmap absent ou non lu. L'image s'encode sur un fil du tampon
// (tamponGLB.soumet) : sa texture a la demande se decode sur ce fil, et ses octets entrent dans
// le tampon a leur rang. (LOCAL-CHANGE (infinite-theater-3d))
func (cg *couchesGLB) texture(doc *gltfDoc, bin *tamponGLB, cle cleImage, textures *tableTextures) (int, error) {
	if cg.images == nil { // LOCAL-CHANGE (infinite-theater-3d): also called for a light's mask, before any layer
		cg.images = map[cleImage]int{}
	}
	if tex, ok := cg.images[cle]; ok {
		return tex, nil
	}
	if !textures.Has(cle.bitmap) || cle.bitmap == 0 {
		return pasDeTexture, nil
	}
	mime := mimePNG
	if cle.role == imageCouleur || cle.role == imageEmissionAlpha {
		mime = mimeJPEG
	}
	tex := ajouteImageDifferee(doc, bin, mime, func() ([]byte, error) {
		t, ok := textures.Get(cle.bitmap)
		if !ok {
			return nil, fmt.Errorf("image of bitmap %08x: texture unreadable", cle.bitmap)
		}
		octets, err := encodeImageCouche(t, cle.role)
		if err != nil {
			return nil, fmt.Errorf("image of bitmap %08x: %w", cle.bitmap, err)
		}
		return octets, nil
	})
	cg.images[cle] = tex
	return tex, nil
}

// encodeImageCouche encode l'image que `role` tire de la texture t : PNG, ou JPEG pour une
// couleur.
func encodeImageCouche(t Texture, role roleImage) ([]byte, error) {
	var buf bytes.Buffer
	var err error
	switch role {
	case imageCouleur:
		err = jpeg.Encode(&buf, t.Image, &jpeg.Options{Quality: qualiteJPEG})
	case imageControle:
		err = png.Encode(&buf, canauxControle(t))
	case imageControleHauteur:
		img := canauxControle(t)
		for i := 0; i+3 < len(img.Pix); i += 4 {
			img.Pix[i+3] = t.Image.Pix[i+2]
		}
		err = png.Encode(&buf, img)
	case imageControleRouge:
		err = png.Encode(&buf, canauxControleRouge(t))
	case imageNormale:
		err = png.Encode(&buf, canauxNormale(t.Image))
	case imageMacroHauteur:
		img := canauxMacro(t.Image)
		for i := 0; i+3 < len(img.Pix); i += 4 {
			img.Pix[i+3] = t.Image.Pix[i]
		}
		err = png.Encode(&buf, img)
	case imageMacro:
		err = png.Encode(&buf, canauxMacro(t.Image))
	case imageASG:
		err = png.Encode(&buf, canauxASG(t))
	case imageEmissionAlpha: // LOCAL-CHANGE (infinite-theater-3d)
		err = jpeg.Encode(&buf, couleurFoisAlpha(t), &jpeg.Options{Quality: qualiteJPEG})
	}
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// couleurFoisAlpha (LOCAL-CHANGE (infinite-theater-3d)): the RGB of a picture times its alpha, opaque;
// a one-channel format (no alpha of its own) is kept as it is.
func couleurFoisAlpha(t Texture) *image.NRGBA {
	src := t.Image
	dst := image.NewNRGBA(src.Rect)
	for i := 0; i+3 < len(src.Pix); i += 4 {
		a := uint32(src.Pix[i+3])
		if t.Monocanal {
			a = 255
		}
		for k := range 3 {
			dst.Pix[i+k] = uint8((uint32(src.Pix[i+k])*a + 127) / 255)
		}
		dst.Pix[i+3] = 255
	}
	return dst
}

// rugositeMonocanal : la rugosite d'une carte de controle a un canal, qui n'en porte pas.
const rugositeMonocanal = 153

// canauxControle : l'alpha (degrade ou metal), l'occlusion (V) et la rugosite (R) d'une carte
// de controle dans une image opaque ; un format a un canal donne son canal, occlusion 1 et une
// rugosite moyenne.
func canauxControle(t Texture) *image.NRGBA {
	src := t.Image
	dst := image.NewNRGBA(src.Rect)
	for i := 0; i+3 < len(src.Pix); i += 4 {
		p := src.Pix[i : i+4 : i+4]
		if t.Monocanal {
			copy(dst.Pix[i:i+4], []uint8{p[0], 255, rugositeMonocanal, 255})
			continue
		}
		copy(dst.Pix[i:i+4], []uint8{p[3], p[1], p[0], 255})
	}
	return dst
}

// canauxControleRouge : comme canauxControle, mais le ROUGE porte l'indice du degrade (le rouge
// de la carte), pas son alpha : les shaders de vegetation ont un alpha constant et portent le
// degrade en rouge. V reste l'occlusion, B la rugosite.
func canauxControleRouge(t Texture) *image.NRGBA {
	src := t.Image
	dst := image.NewNRGBA(src.Rect)
	for i := 0; i+3 < len(src.Pix); i += 4 {
		p := src.Pix[i : i+4 : i+4]
		if t.Monocanal {
			copy(dst.Pix[i:i+4], []uint8{p[0], 255, rugositeMonocanal, 255})
			continue
		}
		copy(dst.Pix[i:i+4], []uint8{p[0], p[1], p[2], 255})
	}
	return dst
}

// canauxNormale : X, Y d'une carte normale a deux canaux et Z = sqrt(1 - X^2 - Y^2).
func canauxNormale(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Rect)
	for i := 0; i+3 < len(src.Pix); i += 4 {
		x, y := float64(src.Pix[i])/127.5-1, float64(src.Pix[i+1])/127.5-1
		z := math.Sqrt(max(0, 1-x*x-y*y))
		copy(dst.Pix[i:i+4], []uint8{src.Pix[i], src.Pix[i+1], uint8(math.Round((z + 1) * 127.5)), 255})
	}
	return dst
}

// canauxMacro : les poids des couches 2, 3, 4 (V, B, A du masque) dans une image opaque, pour
// qu'aucun navigateur ne premultiplie l'alpha.
func canauxMacro(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Rect)
	for i := 0; i+3 < len(src.Pix); i += 4 {
		dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = src.Pix[i+1], src.Pix[i+2], src.Pix[i+3], 255
	}
	return dst
}

// decoupeCouches est la decoupe d'un materiau en couches, regroupee pour que `couche` et
// `applique` ne portent que deux arguments de decoupe. Le lecteur applique un alpha test sur la
// couleur de base au lieu de changer de materiau MASK.
type decoupeCouches interface{ decoupeCouches() }

type sansDecoupe struct{}

func (sansDecoupe) decoupeCouches() {}

type decoupePose struct {
	masque  Texture
	decoupe *Decoupe
}

func (decoupePose) decoupeCouches() {}

func nouveauDecoupe(masque *Texture, decoupe *Decoupe) decoupeCouches {
	if masque == nil || decoupe == nil {
		return sansDecoupe{}
	}
	return decoupePose{masque: *masque, decoupe: decoupe}
}

// couleurMasque ecrit, une fois, la copie de l'image de couleur de la premiere couche avec l'alpha
// du masque de decoupe et rend l'index de texture qui la lit. Les images du tampon ne sont jamais
// reecrites sur place (un reecrit ferait defiler les vues qui suivent) : la copie est ajoutee a la
// suite, et seules les vues qui lisaient l'image d'origine sont remplacees par le lecteur.
func couleurMasque(doc *gltfDoc, bin *tamponGLB, textures *tableTextures, k Couche, d decoupePose) int {
	can := 3
	if d.masque.Monocanal || alphaPlein(d.masque.Image) {
		can = 0
	}
	src := k.Bitmap
	if src == 0 {
		return pasDeTexture
	}
	t, ok := textures.Get(src)
	if !ok || t.Image == nil {
		return pasDeTexture
	}
	// Copie des canaux couleur : l'alpha est remplace par le masque, sans toucher l'image d'origine.
	// LOCAL-CHANGE (infinite-theater-3d): a mask of another size is read at the same place.
	nrgba := image.NewNRGBA(t.Image.Rect)
	copy(nrgba.Pix, t.Image.Pix)
	w, h := t.Image.Rect.Dx(), t.Image.Rect.Dy()
	for i := 0; i+3 < len(nrgba.Pix); i += 4 {
		p := i / 4
		a := float64(pixelA(d.masque.Image, p%w, p/w, w, h)[can]) / 255
		a = math.Pow(a, float64(d.decoupe.Puissance)) + float64(d.decoupe.Ajout)
		nrgba.Pix[i+3] = uint8(math.Round(255 * min(max(a, 0), 1)))
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, nrgba); err != nil {
		return pasDeTexture
	}
	return ajouteImage(doc, bin, buf.Bytes(), mimePNG)
}

// ajouteImage ecrit une image encodee dans le tampon (alignee sur 4 octets) et rend l'index de
// la texture qui la lit avec l'echantillonneur repete du document.
func ajouteImage(doc *gltfDoc, bin *tamponGLB, data []byte, mime string) int {
	assureEchantillonneur(doc)
	off := bin.Len()
	bin.ajoute(data)
	bin.aligne4()
	doc.BufferViews = append(doc.BufferViews, gltfBufferView{ByteOffset: off, ByteLength: len(data)})
	return ajouteTexture(doc, len(doc.BufferViews)-1, mime)
}

// ajouteImageDifferee : ajouteImage dont les octets viennent de `job`, encode sur un fil du
// tampon (tamponGLB.soumet). Le document recoit tout de suite l'image et sa texture, dans l'ordre
// de ajouteImage ; la vue de l'image recoit son offset quand ses octets sont ranges.
func ajouteImageDifferee(doc *gltfDoc, bin *tamponGLB, mime string, job func() ([]byte, error)) int {
	assureEchantillonneur(doc)
	doc.BufferViews = append(doc.BufferViews, gltfBufferView{})
	vue := len(doc.BufferViews) - 1
	tex := ajouteTexture(doc, vue, mime)
	bin.soumet(doc, vue, job)
	return tex
}

// assureEchantillonneur pose l'echantillonneur repete du document, une fois.
func assureEchantillonneur(doc *gltfDoc) {
	if len(doc.Samplers) == 0 {
		doc.Samplers = []gltfSampler{{MagFilter: glLinear, MinFilter: glLinearMipmapLin, WrapS: glRepeat, WrapT: glRepeat}}
		doc.ExtUsed = append(doc.ExtUsed, extTextureTransform)
	}
}

// ajouteTexture ajoute au document l'image de la vue `vue` et la texture qui la lit.
func ajouteTexture(doc *gltfDoc, vue int, mime string) int {
	doc.Images = append(doc.Images, gltfImage{BufferView: vue, MimeType: mime})
	doc.Textures = append(doc.Textures, gltfTexture{Sampler: 0, Source: len(doc.Images) - 1})
	return len(doc.Textures) - 1
}

// pixelA (LOCAL-CHANGE (infinite-theater-3d)) : the pixel of img at the place of pixel (x, y) of
// a w x h image (nearest), as R, G, B, A.
func pixelA(img *image.NRGBA, x, y, w, h int) [4]uint8 {
	iw, ih := img.Rect.Dx(), img.Rect.Dy()
	if iw == 0 || ih == 0 {
		return [4]uint8{255, 255, 255, 255}
	}
	sx, sy := x*iw/max(w, 1), y*ih/max(h, 1)
	o := sy*img.Stride + sx*4
	return [4]uint8{img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3]}
}

// canauxASG (LOCAL-CHANGE (infinite-theater-3d)) : a Forge ASG texture as a control map: the
// ambient occlusion (its red) in green, a middle roughness in blue; a one-channel format gives
// its channel as the occlusion.
func canauxASG(t Texture) *image.NRGBA {
	src := t.Image
	dst := image.NewNRGBA(src.Rect)
	for i := 0; i+3 < len(src.Pix); i += 4 {
		copy(dst.Pix[i:i+4], []uint8{0, src.Pix[i], 128, 255})
	}
	return dst
}

// masqueStyle (LOCAL-CHANGE (infinite-theater-3d)) rend l'index de texture du masque compose
// d'un materiau de style Forge (MasqueStyle), ecrit une fois par composition : R, V, B = poids
// des couches 2, 3, 4. pasDeTexture quand aucune de ses textures n'est lue.
func (cg *couchesGLB) masqueStyle(doc *gltfDoc, bin *tamponGLB, ms MasqueStyle, textures *tableTextures) (int, error) {
	if cg.styles == nil {
		cg.styles = map[MasqueStyle]int{}
	}
	if tex, ok := cg.styles[ms]; ok {
		return tex, nil
	}
	img := composeMasqueStyle(ms, textures)
	if img == nil {
		cg.styles[ms] = pasDeTexture
		return pasDeTexture, nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return 0, fmt.Errorf("style mask: %w", err)
	}
	tex := ajouteImage(doc, bin, buf.Bytes(), mimePNG)
	cg.styles[ms] = tex
	return tex, nil
}

// composeMasqueStyle : the weights of ms's channels at the size of its largest texture, and in
// alpha the opacity of a cut, the ASG's alpha (opaque otherwise); nil when none of its textures
// is read. A missing texture weighs 0.
func composeMasqueStyle(ms MasqueStyle, textures *tableTextures) *image.NRGBA {
	var srcs [3]*image.NRGBA
	w, h := 0, 0
	for i, id := range []uint32{ms.Masque0, ms.Masque1, ms.ASG} {
		if t, ok := textures.Get(id); ok && id != 0 && t.Image != nil {
			srcs[i] = t.Image
			w, h = max(w, t.Image.Rect.Dx()), max(h, t.Image.Rect.Dy())
		}
	}
	if w == 0 || h == 0 {
		return nil
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var px [3][4]uint8
			for i, s := range srcs {
				if s != nil {
					px[i] = pixelA(s, x, y, w, h)
				}
			}
			o := y*dst.Stride + x*4
			for c, src := range ms.Canaux {
				dst.Pix[o+c] = poidsStyle(src, px, ms.Salete)
			}
			dst.Pix[o+3] = 255
			if ms.Decoupe && srcs[2] != nil {
				// LOCAL-CHANGE (infinite-theater-3d): the ASG alpha is the coverage (high on an
				// ivy leaf, low between leaves), so it is the opacity as is, not inverted.
				dst.Pix[o+3] = px[2][3]
			}
		}
	}
	return dst
}

// poidsStyle : the weight `src` reads in the pixels of Mask0, Mask1 and ASG.
func poidsStyle(src SourcePoids, px [3][4]uint8, salete float32) uint8 {
	switch src {
	case poidsMasque0R, poidsMasque0V, poidsMasque0B:
		return px[0][src-poidsMasque0R]
	case poidsMasque1R, poidsMasque1V, poidsMasque1B:
		return px[1][src-poidsMasque1R]
	case poidsSalete:
		g := float64(px[2][2])/255 + float64(salete) - 1
		return uint8(math.Round(255 * min(max(g, 0), 1)))
	}
	return 0
}
