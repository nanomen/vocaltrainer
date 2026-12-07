package main

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const maxScoreNotes = 60000
const maxXMLBytes = 64 << 20

var errLargeScore = errors.New("Слишком большая партитура. Загрузите отдельный фрагмент.")
var errNotation = errors.New("Не удалось прочитать музыкальную разметку партитуры.")

// Work in quarter notes until all parts, repeats and tempo changes have been aligned.
type beatNote struct {
	Note
	tieStart, tieStop bool
}
type tempoPoint struct{ beat, bpm, seconds float64 }
type navMark struct {
	Segno    string `xml:"segno,attr"`
	Coda     string `xml:"coda,attr"`
	DaCapo   string `xml:"dacapo,attr"`
	DalSegno string `xml:"dalsegno,attr"`
	ToCoda   string `xml:"tocoda,attr"`
	Fine     string `xml:"fine,attr"`
}
type bar struct {
	marks           []navMark
	notes           []beatNote
	tempos          []tempoPoint
	length, nominal float64
	meter           string
	forward         bool
	backward        int
	endingStart     string
	endingStop      bool
}
type xmlTrack struct {
	name string
	bars []bar
}
type movement struct{ tracks []xmlTrack }
type staffState struct {
	divisions, nominal float64
	transposes         map[int]int
}
type xmlBudget struct {
	bytes           int64
	notes, measures int
}

// children calls visit for each direct child. Each visit consumes exactly one element.
func children(d *xml.Decoder, visit func(xml.StartElement) error) error {
	for {
		token, err := d.Token()
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if err := visit(t); err != nil {
				return err
			}
		case xml.EndElement:
			return nil
		}
	}
}
func attr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
func readMovement(ctx context.Context, r io.Reader, budget *xmlBudget) (movement, error) {
	var m movement
	d := xml.NewDecoder(r)
	for {
		t, e := d.Token()
		if e != nil {
			return m, e
		}
		root, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		if root.Name.Local != "score-partwise" {
			return m, errNotation
		}
		break
	}
	names := map[string]string{}
	err := children(d, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "part-list":
			var list struct {
				Parts []struct {
					ID   string `xml:"id,attr"`
					Name string `xml:"part-name"`
				} `xml:"score-part"`
			}
			if err := d.DecodeElement(&list, &el); err != nil {
				return err
			}
			for _, p := range list.Parts {
				names[p.ID] = strings.TrimSpace(p.Name)
			}
		case "part":
			if len(m.tracks) >= 512 {
				return errLargeScore
			}
			p := xmlTrack{name: names[attr(el, "id")]}
			state := staffState{divisions: 1, transposes: map[int]int{}}
			err := children(d, func(e xml.StartElement) error {
				if e.Name.Local != "measure" {
					return d.Skip()
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				budget.measures++
				if budget.measures > 60000 {
					return errLargeScore
				}
				b, err := readBar(d, &state, budget)
				if err == nil {
					p.bars = append(p.bars, b)
				}
				return err
			})
			if err != nil {
				return err
			}
			m.tracks = append(m.tracks, p)
		default:
			return d.Skip()
		}
		return nil
	})
	return m, err
}

type marker struct {
	Type string `xml:"type,attr"`
}
type writtenNote struct {
	Pitch *struct {
		Step   string  `xml:"step"`
		Alter  float64 `xml:"alter"`
		Octave int     `xml:"octave"`
	} `xml:"pitch"`
	Chord *struct{} `xml:"chord"`
	Grace *struct{} `xml:"grace"`
	Rest  *struct {
		Measure string `xml:"measure,attr"`
	} `xml:"rest"`
	Duration float64  `xml:"duration"`
	Voice    string   `xml:"voice"`
	Staff    string   `xml:"staff"`
	Ties     []marker `xml:"tie"`
	Tied     []marker `xml:"notations>tied"`
}

var steps = map[string]int{"C": 0, "D": 2, "E": 4, "F": 5, "G": 7, "A": 9, "B": 11}

func readBar(d *xml.Decoder, state *staffState, budget *xmlBudget) (bar, error) {
	var b bar
	var cursor, lastOnset float64
	err := children(d, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "attributes":
			var a struct {
				Divisions float64 `xml:"divisions"`
				Time      struct {
					Beats string `xml:"beats"`
					Unit  int    `xml:"beat-type"`
				} `xml:"time"`
				Transpose []struct {
					Staff     int `xml:"number,attr"`
					Chromatic int `xml:"chromatic"`
					Octaves   int `xml:"octave-change"`
				} `xml:"transpose"`
			}
			if e := d.DecodeElement(&a, &el); e != nil {
				return e
			}
			if a.Divisions > 0 {
				state.divisions = a.Divisions
			}
			if a.Time.Unit > 0 {
				var beats int
				for _, v := range strings.Split(a.Time.Beats, "+") {
					n, _ := strconv.Atoi(strings.TrimSpace(v))
					beats += n
				}
				if beats > 0 {
					state.nominal = float64(beats*4) / float64(a.Time.Unit)
					b.meter = fmt.Sprintf("%s/%d", a.Time.Beats, a.Time.Unit)
				}
			}
			for _, t := range a.Transpose {
				if t.Staff == 0 {
					clear(state.transposes)
				}
				state.transposes[t.Staff] = t.Chromatic + 12*t.Octaves
			}
		case "note":
			var n writtenNote
			if e := d.DecodeElement(&n, &el); e != nil {
				return e
			}
			if n.Grace != nil {
				return nil
			}
			length := n.Duration / state.divisions
			if n.Rest != nil && n.Rest.Measure == "yes" && length == 0 {
				length = state.nominal
			}
			if length <= 0 {
				return nil
			}
			start := cursor
			if n.Chord != nil {
				start = lastOnset
			} else {
				lastOnset = cursor
				cursor += length
			}
			end := start + length
			b.length = math.Max(b.length, end)
			if n.Pitch == nil {
				return nil
			}
			step, ok := steps[n.Pitch.Step]
			if !ok {
				return errNotation
			}
			staff, _ := strconv.Atoi(n.Staff)
			trans, ok := state.transposes[staff]
			if !ok {
				trans = state.transposes[0]
			}
			pitch := (n.Pitch.Octave+1)*12 + step + int(math.Round(n.Pitch.Alter)) + trans
			if pitch < 0 || pitch > 127 {
				return errNotation
			}
			note := beatNote{Note: Note{Pitch: pitch, Start: start, End: end, Staff: n.Staff, Voice: n.Voice}}
			if n.Pitch.Alter != 0 && trans%12 == 0 {
				note.Step = n.Pitch.Step
			}
			ties := n.Ties
			if len(ties) == 0 {
				ties = n.Tied
			}
			for _, t := range ties {
				note.tieStart = note.tieStart || t.Type == "start" || t.Type == "continue"
				note.tieStop = note.tieStop || t.Type == "stop" || t.Type == "continue"
			}
			budget.notes++
			if budget.notes > maxScoreNotes {
				return errLargeScore
			}
			b.notes = append(b.notes, note)
		case "backup", "forward":
			var move struct {
				Duration float64 `xml:"duration"`
			}
			if err := d.DecodeElement(&move, &el); err != nil {
				return err
			}
			delta := move.Duration / state.divisions
			if el.Name.Local == "backup" {
				delta = -delta
			}
			cursor = math.Max(0, cursor+delta)
			b.length = math.Max(b.length, cursor)
		case "direction", "sound":
			tempo, offset, e := readDirection(d, el, &b)
			if e != nil {
				return e
			}
			if tempo > 0 && tempo < 10000 {
				b.tempos = append(b.tempos, tempoPoint{beat: math.Max(0, cursor+offset/state.divisions), bpm: tempo})
			}
		case "barline":
			var line struct {
				Repeat struct {
					Direction string `xml:"direction,attr"`
					Times     int    `xml:"times,attr"`
				} `xml:"repeat"`
				Ending struct {
					Type   string `xml:"type,attr"`
					Number string `xml:"number,attr"`
				} `xml:"ending"`
			}
			if e := d.DecodeElement(&line, &el); e != nil {
				return e
			}
			switch line.Repeat.Direction {
			case "forward":
				b.forward = true
			case "backward":
				b.backward = line.Repeat.Times
				if b.backward < 1 {
					b.backward = 2
				}
			}
			switch line.Ending.Type {
			case "start":
				b.endingStart = line.Ending.Number
			case "stop", "discontinue":
				b.endingStop = true
			}
		default:
			return d.Skip()
		}
		return nil
	})
	b.nominal = state.nominal
	return b, err
}

func readDirection(d *xml.Decoder, el xml.StartElement, b *bar) (bpm, offset float64, err error) {
	type sound struct {
		navMark
		Tempo float64 `xml:"tempo,attr"`
	}
	if el.Name.Local == "sound" {
		var s sound
		err = d.DecodeElement(&s, &el)
		if s.navMark != (navMark{}) {
			b.marks = append(b.marks, s.navMark)
		}
		return s.Tempo, 0, err
	}
	var dir struct {
		Sound     sound   `xml:"sound"`
		Offset    float64 `xml:"offset"`
		Metronome struct {
			Unit      string     `xml:"beat-unit"`
			Dots      []struct{} `xml:"beat-unit-dot"`
			PerMinute string     `xml:"per-minute"`
		} `xml:"direction-type>metronome"`
	}
	if err = d.DecodeElement(&dir, &el); err != nil {
		return
	}
	if dir.Sound.navMark != (navMark{}) {
		b.marks = append(b.marks, dir.Sound.navMark)
	}
	if dir.Sound.Tempo > 0 {
		return dir.Sound.Tempo, dir.Offset, nil
	}
	units := map[string]float64{"whole": 4, "half": 2, "quarter": 1, "eighth": .5, "16th": .25, "32nd": .125}
	value, _ := strconv.ParseFloat(strings.TrimSpace(dir.Metronome.PerMinute), 64)
	return value * units[dir.Metronome.Unit] * (2 - math.Pow(.5, float64(len(dir.Metronome.Dots)))), dir.Offset, nil
}

func loadMovement(ctx context.Context, path string, budget *xmlBudget) (movement, error) {
	var empty movement
	if filepath.Ext(path) != ".mxl" {
		f, err := os.Open(path)
		if err != nil {
			return empty, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return empty, err
		}
		budget.bytes += info.Size()
		if budget.bytes > maxXMLBytes {
			return empty, errLargeScore
		}
		return readMovement(ctx, f, budget)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return empty, err
	}
	defer z.Close()
	manifest, err := z.Open("META-INF/container.xml")
	if err != nil {
		return empty, err
	}
	defer manifest.Close()
	var container struct {
		Roots []struct {
			Path  string `xml:"full-path,attr"`
			Media string `xml:"media-type,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.NewDecoder(io.LimitReader(manifest, 64<<10)).Decode(&container); err != nil {
		return empty, err
	}
	for _, root := range container.Roots {
		if root.Media != "" && root.Media != "application/vnd.recordare.musicxml+xml" {
			continue
		}
		for _, file := range z.File {
			if file.Name == root.Path {
				if file.UncompressedSize64 > uint64(maxXMLBytes-budget.bytes) {
					return empty, errLargeScore
				}
				budget.bytes += int64(file.UncompressedSize64)
				stream, err := file.Open()
				if err != nil {
					return empty, err
				}
				defer stream.Close()
				return readMovement(ctx, io.LimitReader(stream, int64(file.UncompressedSize64)), budget)
			}
		}
	}
	return empty, errNotation
}

// Audiveris numbers separate movements, e.g. score.mvt2.mxl and score.mvt10.mxl.
func movementNumber(path string) int {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	start := strings.LastIndexFunc(name, func(r rune) bool { return r < '0' || r > '9' }) + 1
	n, _ := strconv.Atoi(name[start:])
	return n
}
func readExports(ctx context.Context, paths []string) (Score, error) {
	sort.SliceStable(paths, func(i, j int) bool { return movementNumber(paths[i]) < movementNumber(paths[j]) })
	s := Score{Meter: "4/4", BPM: 120}
	var budget xmlBudget
	var offset float64
	var total int
	for i, path := range paths {
		m, err := loadMovement(ctx, path, &budget)
		if err != nil {
			return s, err
		}
		length, err := appendMovement(ctx, &s, m, offset, i == 0, &total)
		if err != nil {
			return s, err
		}
		offset += length
	}
	parts := s.Parts[:0]
	for _, p := range s.Parts {
		if len(p.Notes) > 0 {
			parts = append(parts, p)
		}
	}
	s.Parts = parts
	if len(s.Parts) == 0 {
		return s, errors.New("В партитуре нет мелодических нот для пения.")
	}
	return s, nil
}
