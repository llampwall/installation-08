// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

// Package himap — textures_table.go : les textures de couche que l'ecriture du GLB lit, soit
// decodees d'avance, soit decodees quand leur image s'ecrit.
package himap

// LOCAL-CHANGE (infinite-theater-3d): new file, see third_party/README.md.

import (
	"context"
	"fmt"
	"log/slog"
)

// tableTextures est la vue en lecture des textures d'un export. Une texture decodee d'avance
// (TexturesCouches) se rend telle quelle ; une texture a la demande (MaillageMonde.texturesAlaDemande)
// a ete lue et decodee une fois a la collecte, qui en a verifie la lecture, puis lachee : Get la
// decode de nouveau dans l'index du jeu. Le build d'une carte tient ainsi une texture decodee par
// fil d'encodage, et non les 1 600 de la carte.
//
// Get et Has se lisent depuis plusieurs fils : la table n'est pas modifiee pendant l'ecriture, et
// l'index du jeu ne l'est qu'en lecture.
type tableTextures struct {
	decodees map[uint32]Texture
	// aLaDemande : les textures lues puis lachees, par GlobalID de bitmap, avec la cote de lecture
	// que la collecte leur a donnee.
	aLaDemande map[uint32]int
	// relit decode une texture a la demande ; nil sans texture a la demande.
	relit func(id uint32, cote int) (Texture, error)
	ctx   context.Context
}

// tableDe rend la vue d'une table de textures decodees, sans texture a la demande.
func tableDe(decodees map[uint32]Texture) *tableTextures {
	return &tableTextures{decodees: decodees}
}

// Has dit (sur une table nil : jamais) si la texture `id` est lue : le parcours s'en sert pour omettre une couche non lue.
func (tt *tableTextures) Has(id uint32) bool {
	if tt == nil {
		return false
	}
	if _, ok := tt.decodees[id]; ok {
		return true
	}
	_, ok := tt.aLaDemande[id]
	return ok
}

// Get rend la texture `id`, decodee de nouveau si elle a ete lachee. Une texture que la collecte
// avait lue et qui ne se relit plus est journalisee et rendue absente. Une texture decodee
// d'avance prime : un bitmap lu en bande d'images (ImagesEmissives) garde sa bande.
func (tt *tableTextures) Get(id uint32) (Texture, bool) {
	if tt == nil {
		return Texture{}, false
	}
	if t, ok := tt.decodees[id]; ok {
		return t, true
	}
	cote, ok := tt.aLaDemande[id]
	if !ok {
		return Texture{}, false
	}
	t, err := tt.relit(id, cote)
	if err != nil {
		slog.WarnContext(tt.ctx, "texture unreadable at write", "bitmap", fmt.Sprintf("%08x", id), "err", err)
		return Texture{}, false
	}
	return t, true
}

// tableTextures rend la vue en lecture des textures de couche du maillage.
func (m *MaillageMonde) tableTextures() *tableTextures {
	tt := &tableTextures{decodees: m.TexturesCouches, aLaDemande: m.texturesAlaDemande, ctx: m.ctxTextures}
	if idx := m.idxTextures; idx != nil {
		tt.relit = func(id uint32, cote int) (Texture, error) { return LitBitmap(idx, id, cote) }
	}
	return tt
}

// aTexture dit si la texture de couche `id` est lue, decodee d'avance ou a la demande.
func (m *MaillageMonde) aTexture(id uint32) bool {
	if _, ok := m.TexturesCouches[id]; ok {
		return true
	}
	_, ok := m.texturesAlaDemande[id]
	return ok
}

// nbTextures rend le nombre de textures de couche lues.
func (m *MaillageMonde) nbTextures() int {
	return len(m.TexturesCouches) + len(m.texturesAlaDemande)
}

// Ferme ferme l'index du jeu que les textures a la demande relisent ; a appeler quand le GLB est
// ecrit, et pas avant. Sans effet repete, ou sans texture a la demande.
func (m *MaillageMonde) Ferme() error {
	if m.idxOuvert == nil {
		return nil
	}
	idx := m.idxOuvert
	m.idxOuvert, m.idxTextures = nil, nil
	return idx.Close()
}
