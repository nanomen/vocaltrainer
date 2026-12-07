package main

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A one-beat pickup, a held note over a tempo change, and an overlapping voice.
const exampleScore = `<score-partwise><part-list><score-part id="A"><part-name>Альт</part-name></score-part></part-list><part id="A">
<measure number="0" implicit="yes">
 <attributes><divisions>4</divisions><time><beats>3</beats><beat-type>4</beat-type></time><transpose><chromatic>-2</chromatic></transpose></attributes>
 <direction><direction-type><metronome><beat-unit>eighth</beat-unit><beat-unit-dot/><per-minute>80</per-minute></metronome></direction-type></direction>
 <note><rest/><duration>4</duration></note></measure>
<measure number="1"><note><pitch><step>D</step><octave>4</octave></pitch><duration>4</duration><voice>1</voice><tie type="start"/></note>
 <note><chord/><pitch><step>F</step><alter>1</alter><octave>4</octave></pitch><duration>4</duration><voice>1</voice></note>
 <direction><sound tempo="120"/></direction>
 <note><pitch><step>D</step><octave>4</octave></pitch><duration>8</duration><voice>1</voice><tie type="stop"/></note>
 <backup><duration>12</duration></backup><forward><duration>4</duration></forward>
 <note><pitch><step>A</step><octave>3</octave></pitch><duration>8</duration><voice>2</voice></note></measure></part></score-partwise>`

func TestReadMusicXML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "score.musicxml")
	if err := os.WriteFile(path, []byte(exampleScore), 0600); err != nil {
		t.Fatal(err)
	}
	zipped := filepath.Join(dir, "score.mxl")
	f, err := os.Create(zipped)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, data := range map[string]string{"ignored.xml": "<unrelated/>", "parts/score.xml": exampleScore, "META-INF/container.xml": `<container><rootfiles><rootfile full-path="parts/score.xml"/></rootfiles></container>`} {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{path, zipped} {
		s, err := readExports(context.Background(), []string{file})
		if err != nil {
			t.Fatal(err)
		}
		want := []Note{{Pitch: 60, Start: 1, End: 3, Voice: "1"}, {Pitch: 64, Start: 1, End: 2, Voice: "1"}, {Pitch: 55, Start: 2, End: 3, Voice: "2"}}
		if s.BPM != 60 || s.Meter != "3/4" || s.Duration != 3 || len(s.Parts) != 1 || s.Parts[0].Name != "Альт" || !reflect.DeepEqual(s.Parts[0].Notes, want) {
			t.Fatalf("%s: %+v", file, s)
		}
	}
	// Use different notes in movement 10 to verify numeric ordering and tempo reset.
	later := filepath.Join(dir, "score10.musicxml")
	if err = os.WriteFile(later, []byte(strings.ReplaceAll(exampleScore, "<step>D</step>", "<step>E</step>")), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := readExports(context.Background(), []string{later, path})
	if err != nil || s.Duration != 6 || s.Parts[0].Notes[0].Pitch != 60 || s.Parts[0].Notes[3] != (Note{Pitch: 62, Start: 4, End: 6, Voice: "1"}) {
		t.Fatalf("movements: %+v %v", s, err)
	}
}
func TestPlaybackOrder(t *testing.T) {
	cases := []struct {
		name string
		bars []bar
		want []int
	}{
		{"endings", []bar{{forward: true}, {backward: 2, endingStart: "1", endingStop: true}, {endingStart: "2", endingStop: true}}, []int{0, 1, 0, 2}},
		{"nested", []bar{{forward: true}, {forward: true}, {backward: 2}, {backward: 2}}, []int{0, 1, 2, 1, 2, 3, 0, 1, 2, 1, 2, 3}},
		{"incomplete", []bar{{}, {backward: 2}, {forward: true}}, []int{0, 1, 2}},
		{"implicit start", []bar{{}, {backward: 3}}, []int{0, 1, 0, 1, 0, 1}},
		{"da capo al fine", []bar{{}, {marks: []navMark{{Fine: "yes"}}}, {marks: []navMark{{DaCapo: "yes"}}}}, []int{0, 1, 2, 0, 1}},
		{"dal segno al coda", []bar{{}, {marks: []navMark{{Segno: "A"}}}, {marks: []navMark{{ToCoda: "B"}}}, {marks: []navMark{{DalSegno: "A"}}}, {marks: []navMark{{Coda: "B"}}}}, []int{0, 1, 2, 3, 1, 2, 4}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := barOrder(tc.bars)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestMusicXMLShapeAndCancellation(t *testing.T) {
	markup := strings.Replace(exampleScore, `<sound tempo="120"/>`, `<sound tempo="120" dacapo="yes"/>`, 1)
	m, err := readMovement(context.Background(), strings.NewReader(markup), &xmlBudget{})
	if err != nil || len(m.tracks[0].bars[1].marks) != 1 || m.tracks[0].bars[1].marks[0].DaCapo != "yes" {
		t.Fatalf("%+v %v", m, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readMovement(ctx, strings.NewReader(exampleScore), &xmlBudget{}); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := readMovement(context.Background(), strings.NewReader("<score-timewise/>"), &xmlBudget{}); err == nil {
		t.Fatal("accepted wrong root")
	}
}
