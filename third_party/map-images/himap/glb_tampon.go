package himap

// LOCAL-CHANGE (infinite-theater-3d): the buffer spills to a temporary file and takes the bytes of
// images encoded on several workers (glb_images_paralleles.go).

import (
	"fmt"
	"io"
	"os"
)

// tailleBlocGLB : la taille d'un bloc du tampon binaire du GLB.
const tailleBlocGLB = 64 << 20

// tamponGLB est le bloc binaire d'un GLB en cours d'ecriture, tenu par blocs de taille fixe.
//
// Un tampon contigu grandi par doublements tient, a chaque agrandissement, l'ancienne et la
// nouvelle copie : sur une carte d'un Go de geometrie, c'est le pic de memoire de la
// construction. Ici rien n'est recopie en grandissant, et le tampon part vers le fichier bloc
// par bloc.
//
// Deux mecanismes bornent encore le temps et la memoire :
//   - versDisque : chaque bloc plein part dans un fichier temporaire et son tampon sert au bloc
//     suivant ; il ne reste en memoire que le bloc en cours, et WriteTo recopie le fichier.
//   - parallele : les images soumises par soumet s'encodent sur plusieurs fils, et leurs octets
//     entrent dans le tampon dans l'ordre des soumissions (glb_images_paralleles.go) ; tout autre
//     acces au tampon attend d'abord les images en cours, de sorte que les offsets sont ceux
//     d'une ecriture sequentielle.
type tamponGLB struct {
	blocs [][]byte
	n     int
	// bloc : la taille d'un bloc ; zero = tailleBlocGLB (les tests la reduisent).
	bloc int
	// spill : le fichier temporaire qui porte les `debut` premiers octets ; nil = tout en memoire.
	spill *os.File
	debut int
	// err : la premiere erreur d'ecriture sur disque ou d'encodage d'image, rendue par WriteTo.
	err error

	file []*imageEnCours
	pool *poolImages
}

func (t *tamponGLB) tailleBloc() int {
	if t.bloc > 0 {
		return t.bloc
	}
	return tailleBlocGLB
}

// Len rend le nombre d'octets ecrits : l'offset du prochain octet dans le bloc binaire.
func (t *tamponGLB) Len() int {
	t.vide()
	return t.n
}

// ajoute copie p a la suite ; l'ecriture en memoire n'echoue jamais.
func (t *tamponGLB) ajoute(p []byte) {
	t.vide()
	t.ajouteBrut(p)
}

// ajouteBrut est ajoute sans ranger d'abord les images en cours : seul leur rangement l'appelle
// directement.
func (t *tamponGLB) ajouteBrut(p []byte) {
	t.n += len(p)
	taille := t.tailleBloc()
	for len(p) > 0 {
		if len(t.blocs) == 0 {
			t.blocs = append(t.blocs, make([]byte, 0, taille))
		} else if len(t.blocs[len(t.blocs)-1]) == taille {
			t.suivant()
		}
		dernier := &t.blocs[len(t.blocs)-1]
		k := min(len(p), taille-len(*dernier))
		*dernier = append(*dernier, p[:k]...)
		p = p[k:]
	}
}

// suivant ouvre le bloc qui suit le dernier, plein : un nouveau bloc en memoire, ou, avec un
// fichier temporaire, le meme tampon vide apres l'avoir verse dans le fichier.
func (t *tamponGLB) suivant() {
	if t.spill == nil {
		t.blocs = append(t.blocs, make([]byte, 0, t.tailleBloc()))
		return
	}
	plein := &t.blocs[len(t.blocs)-1]
	if _, err := t.spill.Write(*plein); err != nil && t.err == nil {
		t.err = fmt.Errorf("glb buffer spill: %w", err)
	}
	t.debut += len(*plein)
	*plein = (*plein)[:0]
}

// versDisque fait passer les blocs pleins par un fichier temporaire de `dir` ; a appeler avant
// toute ecriture. ferme le supprime.
func (t *tamponGLB) versDisque(dir string) error {
	if t.n != 0 || t.spill != nil {
		return fmt.Errorf("glb buffer spill: buffer already in use")
	}
	f, err := os.CreateTemp(dir, "glb-tampon-*.tmp")
	if err != nil {
		return fmt.Errorf("glb buffer spill: %w", err)
	}
	t.spill = f
	return nil
}

// ferme attend les images en cours, puis ferme et supprime le fichier temporaire ; sans effet
// repete, ou sans fichier. A appeler quand le tampon n'est plus lu.
func (t *tamponGLB) ferme() {
	t.attend()
	if t.spill == nil {
		return
	}
	nom := t.spill.Name()
	_ = t.spill.Close()
	_ = os.Remove(nom)
	t.spill = nil
}

// aligne4 complete par des zeros jusqu'au prochain multiple de 4 octets (alignement des vues
// glTF).
func (t *tamponGLB) aligne4() {
	t.vide()
	t.aligne4Brut()
}

func (t *tamponGLB) aligne4Brut() {
	t.ajouteBrut(make([]byte, (4-t.n%4)%4))
}

// Write copie p a la suite (io.Writer) ; ne rend jamais d'erreur.
func (t *tamponGLB) Write(p []byte) (int, error) {
	t.ajoute(p)
	return len(p), nil
}

// WriteByte ecrit un octet (io.ByteWriter) ; ne rend jamais d'erreur.
func (t *tamponGLB) WriteByte(c byte) error {
	t.ajoute([]byte{c})
	return nil
}

// tamponRecopie : la taille du tampon de la recopie du fichier temporaire vers la sortie.
const tamponRecopie = 1 << 20

// WriteTo ecrit le contenu vers w, bloc par bloc ; l'erreur d'ecriture sur disque ou
// d'encodage d'image gardee plus tot est rendue ici.
func (t *tamponGLB) WriteTo(w io.Writer) (int64, error) {
	t.vide()
	if t.err != nil {
		return 0, t.err
	}
	var total int64
	if t.spill != nil && t.debut > 0 {
		n, err := io.CopyBuffer(w, io.NewSectionReader(t.spill, 0, int64(t.debut)), make([]byte, tamponRecopie))
		total += n
		if err != nil {
			return total, err
		}
	}
	for _, b := range t.blocs {
		n, err := w.Write(b)
		total += int64(n)
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// aLecture rend les octets [off, off+len) du tampon ; nil si hors bornes.
func (t *tamponGLB) aLecture(off, n int) []byte {
	t.vide()
	if off < 0 || n < 0 || off+n > t.n {
		return nil
	}
	out := make([]byte, n)
	pos := off
	copied := 0
	for copied < n {
		if pos < t.debut {
			j := min(n-copied, t.debut-pos)
			if _, err := t.spill.ReadAt(out[copied:copied+j], int64(pos)); err != nil {
				return nil
			}
			pos += j
			copied += j
			continue
		}
		blk, b := t.blocMemoire(pos)
		if blk == nil {
			return nil
		}
		j := min(n-copied, len(blk)-b)
		if j <= 0 {
			return nil
		}
		copy(out[copied:], blk[b:b+j])
		pos += j
		copied += j
	}
	return out
}

// blocMemoire rend le bloc en memoire qui porte l'offset `off` et la position de l'octet dans ce
// bloc ; nil quand l'offset est hors du tampon ou deja parti sur disque.
func (t *tamponGLB) blocMemoire(off int) ([]byte, int) {
	if off >= t.n || off < t.debut {
		return nil, 0
	}
	rel := off - t.debut
	k := rel / t.tailleBloc()
	if k >= len(t.blocs) {
		return nil, 0
	}
	return t.blocs[k], rel - k*t.tailleBloc()
}
