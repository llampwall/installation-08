// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package mapmesh

// mode_marks_test.go: the layer now writes every object with the mode labels its presence depends
// on, and the view hides the ones the match's mode does not create. These tests hold the two
// halves to the rule the writer used to apply (it left such objects out): for every object and
// every mode, "written with its marks, then hidden by the mode's labels" is exactly "left out".
// The same cases go to the viewer's own implementation of the rule through a committed file
// (testdata/mode_marks_cases.json, read by web/.../modeMarks.test.ts).

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/JGtm/halo-infinite-files-reader/mapvar"
	"github.com/JGtm/halo-infinite-map-images/himap"
)

var updateModeCases = flag.Bool("update-mode-cases", false, "rewrite testdata/mode_marks_cases.json")

const modeCasesFile = "testdata/mode_marks_cases.json"

// leftOutByTheOldWriter is the rule the variant writer applied before the layer held every mode
// (himap.FiltresMode.ecarte, copied as it was): an object is left out when one of its labels is
// an exclusion label of the mode, or when it carries inclusion filters and none is the mode's.
func leftOutByTheOldWriter(f himap.FiltresMode, o mapvar.Object, isInclude func(int32) bool) bool {
	inclus, actif := false, false
	for _, h := range o.Labels {
		if f.Exclus[h] {
			return true
		}
		if isInclude(h) {
			inclus = true
			actif = actif || f.Inclus[h]
		}
	}
	return inclus && !actif
}

// isIncludeLabel is the old writer's test of an inclusion filter: a label that resolves to
// `<mode>_include`, or the King of the Hill filter, known by its hash alone.
func isIncludeLabel(h int32) bool {
	const suffix = "_include"
	if h == mapvar.LabelHashHillInclude {
		return true
	}
	n := mapvar.LabelName(h)
	return len(n) > len(suffix) && n[len(n)-len(suffix):] == suffix
}

// modeNames: a game variant name for every mode the catalog knows, the way the match list
// words them, plus the names that activate nothing.
var modeNames = []string{
	"", "Ranked:Slayer", "Quick Play:Fiesta", "Ranked:CTF 5 Captures", "Quick Play:Neutral Flag",
	"Ranked:Strongholds", "Ranked:Oddball", "Ranked:King of the Hill", "Quick Play:Land Grab",
	"Quick Play:Stockpile", "Quick Play:Extraction", "Ranked:Assault", "Quick Play:One Bomb",
	"Quick Play:Infection", "Quick Play:Elimination", "Quick Play:Total Control", "Quick Play:Firefight",
	"Custom:Capture the Flag and Oddball",
}

// labelNames: the labels objects carry in these cases: every mode's two filters, the King of the
// Hill filter and marker, Infection's, an unresolved hash and two labels that are no filter.
func labelNames() []int32 {
	h := mapvar.LabelHash
	out := []int32{mapvar.LabelHashHillInclude, mapvar.LabelHashHillMarker, -831896525, h("flag_spawn"), h(mapvar.LabelInfectionInclude)}
	for _, s := range []string{"ctf", "ctf_neutral", "strongholds", "oddball", "landgrab", "stockpile", "extraction", "assault", "infection", "elimination", "totalcontrol", "firefight"} {
		out = append(out, h(s+"_include"), h(s+"_exclude"))
	}
	return slices.Compact(slices.Sorted(slices.Values(out)))
}

// TestModeMarksMatchTheOldWriter: for every set of up to three labels and every mode, the
// object's marks hidden by the mode's labels give the old writer's verdict.
func TestModeMarksMatchTheOldWriter(t *testing.T) {
	labels := labelNames()
	exclusions := ModeExclusions()
	var sets [][]int32
	sets = append(sets, nil)
	for i, a := range labels {
		sets = append(sets, []int32{a})
		for j := i + 1; j < len(labels); j++ {
			sets = append(sets, []int32{a, labels[j]})
			for _, c := range labels[j+1:] {
				sets = append(sets, []int32{a, labels[j], c})
			}
		}
	}
	cases, hidden := 0, 0
	for _, mode := range modeNames {
		f := ModeFilters(mode)
		for _, set := range sets {
			o := mapvar.Object{Labels: set}
			want := leftOutByTheOldWriter(f, o, isIncludeLabel)
			got := f.Ecarte(himap.MarquesDeObjet(o, exclusions))
			cases++
			if want {
				hidden++
			}
			if got != want {
				t.Fatalf("mode %q labels %v: hidden %v, the old writer left it out %v", mode, set, got, want)
			}
		}
	}
	if hidden == 0 || hidden == cases {
		t.Fatalf("degenerate cases: %d of %d hidden", hidden, cases)
	}
}

// TestModeExclusionsHoldEveryModesExclusions: a mark lists only the exclusion labels in
// ModeExclusions, so every label any mode excludes by must be in it.
func TestModeExclusionsHoldEveryModesExclusions(t *testing.T) {
	all := ModeExclusions()
	for _, mode := range modeNames {
		for h := range ModeFilters(mode).Exclus {
			if !all[h] {
				t.Errorf("mode %q excludes by label %d, missing from ModeExclusions", mode, h)
			}
		}
	}
	if len(all) == 0 {
		t.Fatal("no exclusion label")
	}
}

// TestModeLabelsAreTheModesFilters: the labels the server sends the view are the mode's filters,
// sorted, never null in JSON.
func TestModeLabelsAreTheModesFilters(t *testing.T) {
	h := mapvar.LabelHash
	got := ModeLabels("Quick Play:Neutral Flag")
	want := ModeLabelSet{
		Include: sortedInt32(h("ctf_include"), h("ctf_neutral_include")),
		Exclude: sortedInt32(h("ctf_exclude"), h("ctf_neutral_exclude")),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("neutral flag: %+v, want %+v", got, want)
	}
	blob, err := json.Marshal(ModeLabels("Ranked:Slayer"))
	if err != nil || string(blob) != `{"include":[],"exclude":[]}` {
		t.Errorf("slayer: %s %v", blob, err)
	}
}

func sortedInt32(v ...int32) []int32 {
	slices.Sort(v)
	return v
}

// modeCase is one row of the cases file: an object's labels (by name, for the reader), the marks
// the writer gives it, the labels a mode activates, and the verdict.
type modeCase struct {
	Name   string       `json:"name"`
	Mode   string       `json:"mode"`
	Labels []string     `json:"labels"`
	Marks  ModeLabelSet `json:"marks"`
	Active ModeLabelSet `json:"active"`
	Hidden bool         `json:"hidden"`
}

// modeCaseObjects: named objects for the cases file, in the writer's own terms.
var modeCaseObjects = []struct {
	name   string
	labels []string
}{
	{"crate without a label", nil},
	{"grate outside Infection", []string{"infection_exclude"}},
	{"flag stand", []string{"ctf_include", "flag_spawn"}},
	{"central flag stand", []string{"ctf_neutral_include", "flag_spawn"}},
	{"cover removed in CTF", []string{"ctf_exclude"}},
	{"stronghold marker", []string{"strongholds_include"}},
	{"oddball spawn", []string{"oddball_include"}},
	{"zone shared by stronghold and hill", []string{"strongholds_include", "#hill_include"}},
	{"hill marker", []string{"#hill_include", "#hill_marker"}},
	{"infection door", []string{mapvar.LabelInfectionInclude}},
	{"stand shared by two modes, one excluded", []string{"ctf_include", "oddball_include", "strongholds_exclude"}},
	{"unresolved label", []string{"#unresolved"}},
}

func labelOfName(n string) int32 {
	switch n {
	case "#hill_include":
		return mapvar.LabelHashHillInclude
	case "#hill_marker":
		return mapvar.LabelHashHillMarker
	case "#unresolved":
		return -831896525
	}
	return mapvar.LabelHash(n)
}

func buildModeCases() []modeCase {
	var out []modeCase
	for _, mode := range []string{"", "Ranked:Slayer", "Ranked:CTF 5 Captures", "Quick Play:Neutral Flag", "Ranked:Strongholds", "Ranked:Oddball", "Ranked:King of the Hill", "Quick Play:Infection"} {
		f := ModeFilters(mode)
		for _, c := range modeCaseObjects {
			o := mapvar.Object{}
			for _, n := range c.labels {
				o.Labels = append(o.Labels, labelOfName(n))
			}
			marks := himap.MarquesDeObjet(o, ModeExclusions())
			set := ModeLabelSet{Include: []int32{}, Exclude: []int32{}}
			if marks != nil {
				set = ModeLabelSet{Include: nonNil(marks.Inclus), Exclude: nonNil(marks.Exclus)}
			}
			out = append(out, modeCase{
				Name: c.name, Mode: mode, Labels: append([]string{}, c.labels...), Marks: set, Active: ModeLabels(mode),
				Hidden: leftOutByTheOldWriter(f, o, isIncludeLabel),
			})
		}
	}
	return out
}

// marshalModeCases writes one case per line, so the file reads and diffs as a table.
func marshalModeCases(cases []modeCase) ([]byte, error) {
	var out []byte
	for i, c := range cases {
		line, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		sep := ","
		if i == len(cases)-1 {
			sep = ""
		}
		out = append(out, line...)
		out = append(out, sep...)
		out = append(out, '\n')
	}
	return append(append([]byte("[\n"), out...), "]\n"...), nil
}

func nonNil(v []int32) []int32 {
	if v == nil {
		return []int32{}
	}
	return v
}

// TestModeCasesFile: the committed cases the viewer's test reads are the writer's, with the
// verdict of the old writer. `go test ./internal/mapmesh -run TestModeCasesFile -update-mode-cases`
// rewrites the file.
func TestModeCasesFile(t *testing.T) {
	want := buildModeCases()
	if *updateModeCases {
		blob, err := marshalModeCases(want)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(modeCasesFile), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(modeCasesFile, append(blob, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	blob, err := os.ReadFile(modeCasesFile)
	if err != nil {
		t.Fatalf("%v (write it with -update-mode-cases)", err)
	}
	var got []modeCase
	if err := json.Unmarshal(blob, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("testdata/mode_marks_cases.json is out of date: rerun with -update-mode-cases")
	}
	hidden := 0
	for _, c := range got {
		if c.Hidden {
			hidden++
		}
	}
	if hidden == 0 || hidden == len(got) {
		t.Fatalf("degenerate cases file: %d of %d hidden", hidden, len(got))
	}
}
