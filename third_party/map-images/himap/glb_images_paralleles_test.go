// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package himap

// LOCAL-CHANGE (infinite-theater-3d): new file, see third_party/README.md.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// scenarioImages ecrit dans un tampon des images soumises melangees a des ecritures directes (la
// geometrie, qui exige l'offset des images precedentes) et rend le contenu du tampon et le document.
// Les jobs durent des temps differents : l'ordre de fin n'est pas l'ordre de soumission.
func scenarioImages(t *testing.T, tp *tamponGLB) ([]byte, *gltfDoc) {
	t.Helper()
	doc := &gltfDoc{}
	for i := range 40 {
		taille := 1 + (i*37)%200
		octets := bytes.Repeat([]byte{byte(i + 1)}, taille)
		attente := time.Duration((40-i)%7) * time.Millisecond
		ajouteImageDifferee(doc, tp, mimePNG, func() ([]byte, error) {
			time.Sleep(attente)
			return octets, nil
		})
		if i%9 == 8 {
			off := tp.Len()
			_, _ = tp.Write([]byte{0xAA, 0xBB, 0xCC})
			doc.BufferViews = append(doc.BufferViews, gltfBufferView{ByteOffset: off, ByteLength: 3})
			tp.aligne4()
		}
	}
	var out bytes.Buffer
	if _, err := tp.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), doc
}

// TestImagesParallelesMemesOctetsQueSequentiel : des images encodees sur plusieurs fils entrent
// dans le tampon dans l'ordre des soumissions, avec les memes offsets que dans une ecriture
// sequentielle, que le tampon reste en memoire ou passe par un fichier.
func TestImagesParallelesMemesOctetsQueSequentiel(t *testing.T) {
	seq := &tamponGLB{}
	attendu, docAttendu := scenarioImages(t, seq)
	for _, cas := range []struct {
		nom    string
		disque bool
	}{{"memoire", false}, {"disque", true}} {
		t.Run(cas.nom, func(t *testing.T) {
			tp := &tamponGLB{bloc: 64}
			tp.parallele(4)
			if cas.disque {
				if err := tp.versDisque(t.TempDir()); err != nil {
					t.Fatal(err)
				}
				defer tp.ferme()
			}
			got, doc := scenarioImages(t, tp)
			if !bytes.Equal(got, attendu) {
				t.Fatalf("tampon : %d octets, attendu %d, contenu different", len(got), len(attendu))
			}
			if fmt.Sprint(doc.BufferViews) != fmt.Sprint(docAttendu.BufferViews) {
				t.Fatalf("vues differentes :\n%v\n%v", doc.BufferViews, docAttendu.BufferViews)
			}
			if fmt.Sprint(doc.Textures) != fmt.Sprint(docAttendu.Textures) {
				t.Fatalf("textures differentes : %v", doc.Textures)
			}
		})
	}
}

// TestImagesParallelesBornent : jamais plus de fils d'encodage que demande, ni plus d'images
// soumises non rangees que la fenetre.
func TestImagesParallelesBornent(t *testing.T) {
	const fils = 3
	tp := &tamponGLB{}
	tp.parallele(fils)
	doc := &gltfDoc{}
	var actifs, maxActifs atomic.Int32
	maxFile := 0
	for range 60 {
		ajouteImageDifferee(doc, tp, mimePNG, func() ([]byte, error) {
			n := actifs.Add(1)
			for {
				m := maxActifs.Load()
				if n <= m || maxActifs.CompareAndSwap(m, n) {
					break
				}
			}
			time.Sleep(2 * time.Millisecond)
			actifs.Add(-1)
			return []byte{1, 2, 3}, nil
		})
		maxFile = max(maxFile, len(tp.file))
	}
	tp.vide()
	if got := maxActifs.Load(); got > fils {
		t.Fatalf("%d encodages simultanes, plafond %d", got, fils)
	}
	if maxFile > fils*fenetreParTravailleur {
		t.Fatalf("%d images non rangees, fenetre %d", maxFile, fils*fenetreParTravailleur)
	}
	if len(doc.BufferViews) != 60 || tp.Len() != 60*4 {
		t.Fatalf("%d vues, %d octets", len(doc.BufferViews), tp.Len())
	}
}

// TestTravailleursImagesBorne : un fil par processeur Go, entre 1 et maxTravailleursImages.
func TestTravailleursImagesBorne(t *testing.T) {
	avant := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(avant)
	for _, c := range []struct{ procs, want int }{{1, 1}, {4, 4}, {maxTravailleursImages + 8, maxTravailleursImages}} {
		runtime.GOMAXPROCS(c.procs)
		if got := travailleursImages(); got != c.want {
			t.Errorf("GOMAXPROCS %d : %d fils, attendu %d", c.procs, got, c.want)
		}
	}
}

// TestImagesParallelesErreur : l'erreur d'un encodage remonte a la fin, et les images qui suivent
// ne sont pas perdues.
func TestImagesParallelesErreur(t *testing.T) {
	tp := &tamponGLB{}
	tp.parallele(4)
	doc := &gltfDoc{}
	boum := errors.New("boum")
	for i := range 10 {
		ajouteImageDifferee(doc, tp, mimePNG, func() ([]byte, error) {
			if i == 3 {
				return nil, boum
			}
			return []byte{1}, nil
		})
	}
	tp.vide()
	if !errors.Is(tp.err, boum) {
		t.Fatalf("erreur gardee %v", tp.err)
	}
	if _, err := tp.WriteTo(&bytes.Buffer{}); !errors.Is(err, boum) {
		t.Fatalf("WriteTo : %v", err)
	}
}

// TestTamponGLBDisque : un tampon qui passe par un fichier rend les memes octets, ne garde en
// memoire qu'un bloc, se relit par aLecture de part et d'autre de la frontiere, et son fichier
// disparait a la fermeture.
func TestTamponGLBDisque(t *testing.T) {
	dir := t.TempDir()
	tp := &tamponGLB{bloc: 16}
	if err := tp.versDisque(dir); err != nil {
		t.Fatal(err)
	}
	defer tp.ferme()
	var attendu bytes.Buffer
	for i := range 100 {
		p := bytes.Repeat([]byte{byte(i)}, 1+i%11)
		_, _ = tp.Write(p)
		attendu.Write(p)
	}
	if len(tp.blocs) != 1 || cap(tp.blocs[0]) != 16 {
		t.Fatalf("%d blocs en memoire, capacite %d : le tampon doit tenir un seul bloc", len(tp.blocs), cap(tp.blocs[0]))
	}
	if tp.Len() != attendu.Len() || tp.debut == 0 {
		t.Fatalf("Len %d (attendu %d), debut %d", tp.Len(), attendu.Len(), tp.debut)
	}
	for _, c := range [][2]int{{0, 5}, {10, 40}, {tp.debut - 3, 6}, {attendu.Len() - 7, 7}, {0, attendu.Len()}} {
		if got := tp.aLecture(c[0], c[1]); !bytes.Equal(got, attendu.Bytes()[c[0]:c[0]+c[1]]) {
			t.Fatalf("aLecture(%d, %d) differe", c[0], c[1])
		}
	}
	var out bytes.Buffer
	if _, err := tp.WriteTo(&out); err != nil || !bytes.Equal(out.Bytes(), attendu.Bytes()) {
		t.Fatalf("WriteTo : %v, identique %v", err, bytes.Equal(out.Bytes(), attendu.Bytes()))
	}
	tp.ferme()
	tp.ferme()
	if restes, _ := filepath.Glob(filepath.Join(dir, "*")); len(restes) != 0 {
		t.Fatalf("fichiers restants : %v", restes)
	}
	if err := (&tamponGLB{n: 1}).versDisque(dir); err == nil {
		t.Fatal("versDisque sur un tampon deja ecrit doit echouer")
	}
}

// TestTableTexturesALaDemande : une texture a la demande est dite lue sans pixel, se decode a la
// demande, et la table decodee prime ; une texture qui ne se relit plus est rendue absente.
func TestTableTexturesALaDemande(t *testing.T) {
	relues := 0
	tt := &tableTextures{
		decodees:   map[uint32]Texture{1: {Monocanal: true}},
		aLaDemande: map[uint32]int{1: 64, 2: 128, 3: 128},
		ctx:        context.Background(),
		relit: func(id uint32, cote int) (Texture, error) {
			relues++
			if id == 3 {
				return Texture{}, errors.New("illisible")
			}
			return Texture{Image: image.NewNRGBA(image.Rect(0, 0, cote, 1))}, nil
		},
	}
	if !tt.Has(1) || !tt.Has(2) || tt.Has(9) {
		t.Fatal("Has")
	}
	if g, ok := tt.Get(1); !ok || !g.Monocanal || relues != 0 {
		t.Fatalf("la table decodee prime : %+v, %d relectures", g, relues)
	}
	if g, ok := tt.Get(2); !ok || g.Image.Rect.Dx() != 128 || relues != 1 {
		t.Fatalf("relecture a la cote retenue : %+v", g)
	}
	if _, ok := tt.Get(3); ok {
		t.Fatal("une texture qui ne se relit plus est absente")
	}
	if _, ok := tt.Get(9); ok {
		t.Fatal("texture inconnue")
	}
}

// TestEcritGLBMemesOctetsParalleleEtSequentiel : un export a plusieurs couches rend le meme
// fichier avec un fil et avec plusieurs, tampon en memoire ou sur disque.
func TestEcritGLBMemesOctetsParalleleEtSequentiel(t *testing.T) {
	avant := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(avant)
	ecrit := func(procs int, disque bool) []byte {
		runtime.GOMAXPROCS(procs)
		m := maillageDeCouchesPourParallele()
		if disque {
			m.RepertoireTampon = t.TempDir()
		}
		var buf bytes.Buffer
		if err := EcritGLB(&buf, m, "test", nil); err != nil {
			t.Fatal(err)
		}
		if disque {
			if restes, _ := os.ReadDir(m.RepertoireTampon); len(restes) != 0 {
				t.Fatalf("fichier temporaire restant : %v", restes)
			}
		}
		return buf.Bytes()
	}
	seq := ecrit(1, false)
	for _, c := range []struct {
		procs  int
		disque bool
	}{{4, false}, {4, true}, {1, true}} {
		if got := ecrit(c.procs, c.disque); !bytes.Equal(got, seq) {
			t.Fatalf("GOMAXPROCS %d, disque %v : %d octets, attendu %d identiques", c.procs, c.disque, len(got), len(seq))
		}
	}
}

// maillageDeCouchesPourParallele : une dizaine de materiaux en couches, chacun avec ses images.
func maillageDeCouchesPourParallele() *MaillageMonde {
	pixel := func(v uint8) Texture {
		img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		for i := range img.Pix {
			img.Pix[i] = v + uint8(i%251)
		}
		return Texture{Image: img}
	}
	m := &MaillageMonde{
		Structure: GroupeMaillage{
			Sommets: []float32{0, 0, 0, 1, 0, 0, 0, 1, 0},
			UV:      [NJeuxUV][]float32{{0, 0, 1, 0, 0, 1}, {0, 0, 1, 0, 0, 1}, {0, 0, 4, 0, 0, 4}},
			Indices: map[uint32][]uint32{},
		},
		Materiaux:       map[uint32]Materiau{},
		TexturesCouches: map[uint32]Texture{},
	}
	for i := uint32(1); i <= 12; i++ {
		m.Structure.Indices[i] = []uint32{0, 1, 2}
		base := 0x100 * i
		m.Materiaux[i] = Materiau{ID: i, Couches: &Couches{Masque: base + 9, JeuUV: jeuUVNiveau, Couches: []Couche{
			{Sorte: CoucheCouleur, Bitmap: base + 1, Transfo: transfoNeutre, Teinte: [3]float32{1, 1, 1}, Opacite: 1, Normale: base + 2, IntensiteNormale: 1, Controle: base + 3},
			{Sorte: CoucheCouleur, Bitmap: base + 4, Transfo: transfoNeutre, Teinte: [3]float32{1, 1, 1}, Opacite: 1},
		}}}
		for k := uint32(1); k <= 9; k++ {
			m.TexturesCouches[base+k] = pixel(uint8(i*16 + k))
		}
	}
	return m
}
