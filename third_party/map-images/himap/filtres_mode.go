// Package himap — filtres_mode.go (LOCAL-CHANGE (infinite-theater-3d)) : les objets d'une
// variante dont la presence depend du mode de jeu de la partie.
//
// Un objet du `.mvar` porte des labels de mode : `<mode>_include` (il n'existe que dans ce mode)
// et `<mode>_exclude` (il n'existe pas dans ce mode), voir mapvar/objectives.go. Un objet qui
// porte plusieurs `_include` existe dans chacun de ces modes (une zone de Bastion qui sert aussi
// de colline).
//
// La couche d'objets d'une carte est la meme pour tous les modes : chaque objet s'ecrit, et ceux
// dont la presence depend du mode portent leurs MARQUES (les labels d'inclusion et d'exclusion
// qu'ils portent, MarquesMode). La vue masque au chargement ceux que le mode de la partie ne cree
// pas, par la regle de FiltresMode.Ecarte : un objet reste s'il n'a pas de filtre d'inclusion ou
// si l'un d'eux est celui du mode, et un filtre d'exclusion du mode le retire.
//
// CE QUE LE MODE RETIRE d'une partie a Slayer : les socles de drapeau (`ctf_include`), le point
// d'apparition du crane (`oddball_include`), les reperes au sol des zones (type -877512201,
// `strongholds_include`, `landgrab_include`, `firefight_include` et le filtre de KOTH connu par
// son seul hash) et les objets du seul mode Infection.
package himap

import (
	"slices"
	"strings"

	"github.com/JGtm/halo-infinite-files-reader/mapvar"
)

// FiltresMode sont les labels de mode (par hash) que le mode de la partie active : ses filtres
// d'inclusion et ses filtres d'exclusion. La valeur zero est une partie sans mode connu : aucun
// objet a filtre d'inclusion n'y est cree.
type FiltresMode struct {
	Inclus map[int32]bool
	Exclus map[int32]bool
}

// MarquesMode sont les labels de mode d'un objet : ses filtres d'inclusion et ses labels
// d'exclusion, sans doublon, dans l'ordre de l'objet. C'est tout ce dont la vue a besoin pour
// decider, avec les FiltresMode de la partie, si le mode cree l'objet.
type MarquesMode struct {
	Inclus []int32
	Exclus []int32
}

// suffixeInclusion : le suffixe des labels de filtre d'inclusion par mode (mapvar.isModeIncludeLabel).
const suffixeInclusion = "_include"

// estFiltreInclusion dit si un label est un filtre d'inclusion par mode : un label resolu en
// `<mode>_include`, ou le filtre de KOTH, dont le nom n'est pas retrouve mais le role etabli.
// Un hash non resolu n'est jamais juge.
func estFiltreInclusion(h int32) bool {
	if h == mapvar.LabelHashHillInclude {
		return true
	}
	n := mapvar.LabelName(h)
	return len(n) > len(suffixeInclusion) && strings.HasSuffix(n, suffixeInclusion)
}

// MarquesDeObjet rend les marques de l'objet : ses filtres d'inclusion, et ceux de ses labels qui
// sont dans `exclusions`, l'ensemble des labels dont un mode retire un objet (il doit contenir
// tous les FiltresMode.Exclus qu'une partie peut activer). Nil pour un objet dont la presence ne
// depend d'aucun mode.
func MarquesDeObjet(o mapvar.Object, exclusions map[int32]bool) *MarquesMode {
	var m MarquesMode
	for _, h := range o.Labels {
		switch {
		case estFiltreInclusion(h):
			if !slices.Contains(m.Inclus, h) {
				m.Inclus = append(m.Inclus, h)
			}
		case exclusions[h]:
			if !slices.Contains(m.Exclus, h) {
				m.Exclus = append(m.Exclus, h)
			}
		}
	}
	if m.Inclus == nil && m.Exclus == nil {
		return nil
	}
	return &m
}

// Ecarte dit si le mode ne cree pas l'objet de marques `m` : l'un de ses labels est un filtre
// d'exclusion du mode, ou il porte des filtres d'inclusion dont aucun n'est celui du mode. Un
// objet sans marque (nil) existe dans tous les modes.
func (f FiltresMode) Ecarte(m *MarquesMode) bool {
	if m == nil {
		return false
	}
	for _, h := range m.Exclus {
		if f.Exclus[h] {
			return true
		}
	}
	if len(m.Inclus) == 0 {
		return false
	}
	for _, h := range m.Inclus {
		if f.Inclus[h] {
			return false
		}
	}
	return true
}

// extras rend les marques telles que le GLB les publie : `{"include": [...], "exclude": [...]}`,
// une liste vide omise.
func (m *MarquesMode) extras() map[string]any {
	out := map[string]any{}
	if len(m.Inclus) > 0 {
		out["include"] = m.Inclus
	}
	if len(m.Exclus) > 0 {
		out["exclude"] = m.Exclus
	}
	return out
}
