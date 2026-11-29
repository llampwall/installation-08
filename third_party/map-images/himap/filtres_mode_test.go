package himap

// LOCAL-CHANGE (infinite-theater-3d): tests of filtres_mode.go, without game files.

import (
	"reflect"
	"testing"

	"github.com/JGtm/halo-infinite-files-reader/mapvar"
)

// exclusionsDeTest : les labels d'exclusion que les filtres de ces tests peuvent porter.
func exclusionsDeTest() map[int32]bool {
	h := mapvar.LabelHash
	return map[int32]bool{h("ctf_exclude"): true, h("ctf_neutral_exclude"): true, h("strongholds_exclude"): true}
}

// TestMarquesDeLObjet : un objet ne porte que les labels dont sa presence depend (filtres
// d'inclusion et labels d'exclusion), sans doublon ; un objet sans tel label ne porte aucune
// marque, et un label non resolu n'en est pas un.
func TestMarquesDeLObjet(t *testing.T) {
	h := mapvar.LabelHash
	objet := func(labels ...int32) mapvar.Object { return mapvar.Object{Labels: labels} }
	cas := []struct {
		nom  string
		o    mapvar.Object
		veut *MarquesMode
	}{
		{"caisse sans label", objet(), nil},
		{"label non resolu", objet(-831896525), nil},
		{"grille hors Infection", objet(h("infection_exclude")), nil},
		{"socle de drapeau", objet(h("ctf_include"), h("flag_spawn")), &MarquesMode{Inclus: []int32{h("ctf_include")}}},
		{"colline", objet(mapvar.LabelHashHillInclude, mapvar.LabelHashHillMarker), &MarquesMode{Inclus: []int32{mapvar.LabelHashHillInclude}}},
		{"couvert retire en CTF", objet(h("ctf_exclude")), &MarquesMode{Exclus: []int32{h("ctf_exclude")}}},
		{"zone de Bastion et colline", objet(h("strongholds_include"), mapvar.LabelHashHillInclude, h("strongholds_include")),
			&MarquesMode{Inclus: []int32{h("strongholds_include"), mapvar.LabelHashHillInclude}}},
		{"inclusion et exclusion", objet(h("ctf_exclude"), h("strongholds_include")),
			&MarquesMode{Inclus: []int32{h("strongholds_include")}, Exclus: []int32{h("ctf_exclude")}}},
	}
	for _, c := range cas {
		if got := MarquesDeObjet(c.o, exclusionsDeTest()); !reflect.DeepEqual(got, c.veut) {
			t.Errorf("%s : %+v, attendu %+v", c.nom, got, c.veut)
		}
	}
}

// TestFiltresModeEcarte : un objet a filtres d'inclusion n'existe que dans l'un de ses modes ; un
// filtre d'exclusion du mode le retire ; un objet sans marque reste.
func TestFiltresModeEcarte(t *testing.T) {
	h := mapvar.LabelHash
	objet := func(labels ...int32) *MarquesMode {
		return MarquesDeObjet(mapvar.Object{Labels: labels}, exclusionsDeTest())
	}
	sansMode := FiltresMode{}
	ctf := FiltresMode{Inclus: map[int32]bool{h("ctf_include"): true}, Exclus: map[int32]bool{h("ctf_exclude"): true}}
	koth := FiltresMode{Inclus: map[int32]bool{mapvar.LabelHashHillInclude: true}}
	cas := []struct {
		nom   string
		f     FiltresMode
		m     *MarquesMode
		ecart bool
	}{
		{"caisse sans label", sansMode, objet(), false},
		{"grille hors Infection", sansMode, objet(h("infection_exclude")), false},
		{"label non resolu", sansMode, objet(-831896525), false},
		{"socle de drapeau a Slayer", sansMode, objet(h("ctf_include"), h("flag_spawn")), true},
		{"repere de colline a Slayer", sansMode, objet(mapvar.LabelHashHillInclude, mapvar.LabelHashHillMarker), true},
		{"socle de drapeau en CTF", ctf, objet(h("ctf_include"), h("flag_spawn")), false},
		{"socle central en CTF a deux drapeaux", ctf, objet(h("ctf_neutral_include"), h("flag_spawn")), true},
		{"couvert retire en CTF", ctf, objet(h("ctf_exclude")), true},
		{"repere de Bastion en CTF", ctf, objet(h("strongholds_include")), true},
		{"zone de Bastion et colline en KOTH", koth, objet(h("strongholds_include"), mapvar.LabelHashHillInclude), false},
		{"porte d'Infection en KOTH", koth, objet(h(mapvar.LabelInfectionInclude)), true},
	}
	for _, c := range cas {
		if got := c.f.Ecarte(c.m); got != c.ecart {
			t.Errorf("%s : ecarte %v, attendu %v", c.nom, got, c.ecart)
		}
	}
}

// TestObjetHorsModeEstPose : l'objet que le mode ne cree pas n'est plus ecarte a la pose : il suit
// le meme chemin que dans son mode (ici jusqu'au modele, absent) et se compte parmi les objets
// qui dependent du mode.
func TestObjetHorsModeEstPose(t *testing.T) {
	o := mapvar.Object{TypeID: -877512201, Flags: 1, Labels: []int32{mapvar.LabelHash("landgrab_include")}}
	var m MaillageMonde
	var b BilanVariante
	m.poseVarianteTeinte(OptionsVariante{Objets: []mapvar.Object{o}}, nil, nil, &b)
	if b.SelonMode != 1 || b.SansModele != 1 {
		t.Fatalf("bilan %+v", b)
	}
	if b.Poses != 0 {
		t.Fatalf("pose sans modele : %+v", b)
	}
}

// TestMarquesDesPoses : toutes les poses d'un objet, piece de kit comprise, portent ses marques ;
// celles des autres objets n'en portent pas.
func TestMarquesDesPoses(t *testing.T) {
	pv := posesDeTest()
	marques := &MarquesMode{Inclus: []int32{7}}
	marquePoses(pv.Poses[3:], marques)
	for i, p := range pv.Poses {
		if want := i == 3; (p.Modes != nil) != want {
			t.Errorf("pose %d : marques %+v", i, p.Modes)
		}
	}
	marquePoses(pv.Poses[:1], nil)
	if pv.Poses[0].Modes != nil {
		t.Error("une absence de marque ne marque rien")
	}
}

// TestObjetsDeTousLesModesSontPosesEtMarques : la couche tient les objets de tous les modes. Un
// objet sans label, un socle de drapeau (`ctf_include`) et un couvert retire en CTF
// (`ctf_exclude`) sont poses ; les deux derniers portent leurs marques sur leurs placements et
// dans la table des objets, le premier aucune.
func TestObjetsDeTousLesModesSontPosesEtMarques(t *testing.T) {
	h := mapvar.LabelHash
	const typ = 4242
	asset := &RuntimeGeoAsset{}
	pv := &PosesVariante{
		Geometries: []GeometrieVariante{{Maillage: GroupeMaillage{
			Sommets: []float32{0, 0, 0, 1, 0, 0, 0, 1, 0},
			Indices: map[uint32][]uint32{1: {0, 1, 2}},
		}}},
		parCle: map[cleGeometrie]int{{asset: asset, maillages: "false [0]"}: 0},
	}
	for j := range pv.Geometries[0].Maillage.UV {
		pv.Geometries[0].Maillage.UV[j] = make([]float32, 6)
	}
	modele := &modeleVariante{modelePose: modelePose{asset: asset, maillages: []int{0}}, ombre: map[int]bool{}}
	modele.telescopage.rapport = [3]float64{1, 1, 1}
	objet := func(labels ...int32) mapvar.Object {
		return mapvar.Object{TypeID: typ, Flags: 1, Labels: labels, Forward: mapvar.Vec3{Y: 1}, Up: mapvar.Vec3{Z: 1}}
	}
	opts := OptionsVariante{
		Objets:         []mapvar.Object{objet(), objet(h("ctf_include")), objet(h("ctf_exclude"))},
		ExclusionsMode: exclusionsDeTest(),
	}
	m := MaillageMonde{Poses: pv}
	var b BilanVariante
	m.poseVarianteTeinte(opts, map[int32]*modeleVariante{typ: modele}, nil, &b)
	if b.Poses != 3 || b.SelonMode != 2 || b.SansModele != 0 {
		t.Fatalf("bilan %+v", b)
	}
	want := []*MarquesMode{nil, {Inclus: []int32{h("ctf_include")}}, {Exclus: []int32{h("ctf_exclude")}}}
	if len(pv.Poses) != 3 || len(m.Objets) != 3 {
		t.Fatalf("%d placements, %d objets", len(pv.Poses), len(m.Objets))
	}
	for i := range want {
		if !reflect.DeepEqual(pv.Poses[i].Modes, want[i]) || !reflect.DeepEqual(m.Objets[i].Modes, want[i]) {
			t.Errorf("objet %d : placement %+v, table %+v, attendu %+v", i, pv.Poses[i].Modes, m.Objets[i].Modes, want[i])
		}
	}
}
