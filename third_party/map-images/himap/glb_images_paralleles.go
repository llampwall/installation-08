// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

// Package himap — glb_images_paralleles.go : l'encodage des images d'un GLB sur plusieurs fils.
//
// Le fichier reste octet pour octet celui d'une ecriture sequentielle : les images entrent dans le
// tampon dans l'ordre ou le parcours les demande, et leur vue, image et texture sont posees tout
// de suite dans le document (leurs index sont ceux d'avant). Seuls les octets d'une image, donc
// son offset, arrivent plus tard : soumet pose une vue vide et lance l'encodage ; les octets sont
// ranges, dans l'ordre, des que l'image de tete est prete, que la fenetre est pleine ou qu'un
// autre acces au tampon demande un offset (vide).
package himap

// LOCAL-CHANGE (infinite-theater-3d): new file, see third_party/README.md.

import "runtime"

const (
	// maxTravailleursImages plafonne les fils d'encodage : chacun tient une texture decodee, ses
	// canaux recombines et l'image encodee, soit quelques dizaines de Mo a 1 024 pixels de cote.
	maxTravailleursImages = 8
	// fenetreParTravailleur : les images soumises et pas encore rangees, par fil. Elles tiennent
	// leurs octets encodes, ce qui borne la memoire en plus des fils eux-memes.
	fenetreParTravailleur = 4
)

// travailleursImages rend le nombre de fils d'encodage d'un export : un par processeur Go
// disponible, dans [1, maxTravailleursImages].
func travailleursImages() int {
	return min(max(runtime.GOMAXPROCS(0), 1), maxTravailleursImages)
}

// poolImages borne les encodages simultanes et les images soumises non rangees.
type poolImages struct {
	sem     chan struct{}
	fenetre int
}

// imageEnCours est une image soumise : son encodage tourne, sa vue du document attend son offset.
type imageEnCours struct {
	fait   chan struct{}
	octets []byte
	err    error
	doc    *gltfDoc
	vue    int
}

// parallele active l'encodage sur n fils (n < 2 : sequentiel, l'image est rangee a la soumission).
func (t *tamponGLB) parallele(n int) {
	if n < 2 {
		t.pool = nil
		return
	}
	t.pool = &poolImages{sem: make(chan struct{}, n), fenetre: n * fenetreParTravailleur}
}

// soumet encode une image par `job` et la range dans le tampon a la suite des precedentes ; la
// vue `vue` de `doc` recoit alors son offset et sa taille. Sans parallele, l'image est rangee
// tout de suite.
func (t *tamponGLB) soumet(doc *gltfDoc, vue int, job func() ([]byte, error)) {
	it := &imageEnCours{fait: make(chan struct{}), doc: doc, vue: vue}
	if t.pool == nil {
		t.vide()
		it.octets, it.err = job()
		close(it.fait)
		t.emet(it)
		return
	}
	for len(t.file) >= t.pool.fenetre {
		t.emet(t.depile())
	}
	t.file = append(t.file, it)
	pool := t.pool
	go func() {
		pool.sem <- struct{}{}
		defer func() {
			<-pool.sem
			close(it.fait)
		}()
		it.octets, it.err = job()
	}()
	for len(t.file) > 0 {
		select {
		case <-t.file[0].fait:
			t.emet(t.depile())
		default:
			return
		}
	}
}

func (t *tamponGLB) depile() *imageEnCours {
	it := t.file[0]
	t.file[0] = nil
	t.file = t.file[1:]
	return it
}

// emet attend l'image `it` et la range a la suite du tampon, alignee sur 4 octets.
func (t *tamponGLB) emet(it *imageEnCours) {
	<-it.fait
	if it.err != nil && t.err == nil {
		t.err = it.err
	}
	off := t.n
	t.ajouteBrut(it.octets)
	t.aligne4Brut()
	it.doc.BufferViews[it.vue].ByteOffset = off
	it.doc.BufferViews[it.vue].ByteLength = len(it.octets)
	it.octets = nil
}

// vide range toutes les images en cours : apres lui, le tampon et les vues du document sont a jour.
func (t *tamponGLB) vide() {
	for len(t.file) > 0 {
		t.emet(t.depile())
	}
}

// attend laisse finir les encodages en cours sans les ranger : leurs fils lisent les textures et
// l'index du jeu, qui ne doivent pas disparaitre sous eux.
func (t *tamponGLB) attend() {
	for len(t.file) > 0 {
		<-t.depile().fait
	}
}
