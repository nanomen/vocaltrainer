package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

type Note struct {
	Pitch   int     `json:"pitch"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Step    string  `json:"step,omitempty"` // Written letter for enharmonic spellings in MusicXML.
	Staff   string  `json:"staff,omitempty"`
	Program int     `json:"program,omitempty"` // One-based GM program when a channel changes instruments.
	Voice   string  `json:"voice,omitempty"`
}
type Part struct {
	Name  string `json:"name"`
	Notes []Note `json:"notes"`
}
type Score struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Composer string   `json:"composer"`
	BPM      int      `json:"bpm"`
	Meter    string   `json:"meter"`
	Duration float64  `json:"duration"`
	Parts    []Part   `json:"parts"`
	Source   string   `json:"source"`
	Warnings []string `json:"warnings,omitempty"`
}
type heldNote struct {
	tick    int64
	program int
}
type tickNote struct {
	pitch, program int
	start, end     int64
}
type tempo struct {
	tick int64
	us   uint32
	sec  float64
}
type rawPart struct {
	name  string
	notes []tickNote
}

var badMidi = errors.New("Некорректный или повреждённый MIDI-файл.")

func variable(r *bytes.Reader) (int64, error) {
	var n int64
	for i := 0; i < 4; i++ {
		b, e := r.ReadByte()
		if e != nil {
			return 0, badMidi
		}
		n = (n << 7) | int64(b&127)
		if b < 128 {
			return n, nil
		}
	}
	return 0, badMidi
}
func parseMIDI(data []byte) (Score, error) {
	s := Score{Meter: "4/4"}
	if len(data) < 14 || string(data[:4]) != "MThd" {
		return s, badMidi
	}
	head := int(binary.BigEndian.Uint32(data[4:8]))
	if head < 6 || head > len(data)-8 {
		return s, badMidi
	}
	format, count, div := binary.BigEndian.Uint16(data[8:]), int(binary.BigEndian.Uint16(data[10:])), binary.BigEndian.Uint16(data[12:])
	if format > 1 || div&0x8000 != 0 || div == 0 {
		return s, errors.New("Поддерживаются MIDI типа 0 и 1 с метрическим делением времени.")
	}
	if count < 1 || count > 512 {
		return s, badMidi
	}
	off := head + 8
	tempos := []tempo{{0, 500000, 0}}
	var parts []rawPart
	total := 0
	for ti := 0; ti < count; ti++ {
		if off+8 > len(data) || string(data[off:off+4]) != "MTrk" {
			return s, badMidi
		}
		size := int(binary.BigEndian.Uint32(data[off+4:]))
		off += 8
		if size > len(data)-off {
			return s, badMidi
		}
		r := bytes.NewReader(data[off : off+size])
		off += size
		var tick int64
		var running byte
		name := ""
		var channels [16][]tickNote
		var programs [16]int
		starts := map[int][]heldNote{}
		for r.Len() > 0 {
			dt, e := variable(r)
			if e != nil {
				return s, e
			}
			tick += dt
			b, e := r.ReadByte()
			if e != nil {
				return s, badMidi
			}
			if b < 128 {
				if running == 0 {
					return s, badMidi
				}
				r.UnreadByte()
				b = running
			}
			if b >= 0xf0 {
				running = 0
				var kind byte
				if b == 0xff {
					kind, e = r.ReadByte()
					if e != nil {
						return s, badMidi
					}
				} else if b != 0xf0 && b != 0xf7 {
					return s, badMidi
				}
				n, e := variable(r)
				if e != nil || n > int64(r.Len()) {
					return s, badMidi
				}
				if b == 0xff && kind == 0x51 && n == 3 {
					var v [3]byte
					io.ReadFull(r, v[:])
					us := uint32(v[0])<<16 | uint32(v[1])<<8 | uint32(v[2])
					if us > 0 {
						tempos = append(tempos, tempo{tick, us, 0})
					}
				} else if b == 0xff && kind == 3 && n < 512 {
					v := make([]byte, n)
					io.ReadFull(r, v)
					if utf8.Valid(v) {
						name = strings.TrimSpace(string(v))
					}
				} else if b == 0xff && kind == 0x58 && n == 4 && tick == 0 {
					var v [4]byte
					io.ReadFull(r, v[:])
					if v[1] < 8 {
						s.Meter = fmt.Sprintf("%d/%d", v[0], 1<<v[1])
					}
				} else {
					r.Seek(n, io.SeekCurrent)
				}
				continue
			}
			running = b
			ch, kind := int(b&15), b>>4
			key, e := r.ReadByte()
			if e != nil || key > 127 {
				return s, badMidi
			}
			var vel byte
			if kind != 12 && kind != 13 {
				vel, e = r.ReadByte()
				if e != nil || vel > 127 {
					return s, badMidi
				}
			}
			if ch == 9 {
				continue
			}
			if kind == 12 {
				programs[ch] = int(key)
				continue
			}
			id := ch*128 + int(key)
			if kind == 9 && vel > 0 {
				starts[id] = append(starts[id], heldNote{tick, programs[ch]})
				total++
				if total > 60000 {
					return s, errors.New("Слишком много нот. Загрузите отдельный фрагмент партитуры.")
				}
			} else if kind == 8 || kind == 9 {
				a := starts[id]
				if len(a) > 0 {
					if tick > a[0].tick {
						channels[ch] = append(channels[ch], tickNote{int(key), a[0].program, a[0].tick, tick})
					}
					starts[id] = a[1:]
				}
			}
		}
		for id, vals := range starts {
			for _, v := range vals {
				if tick > v.tick {
					channels[id/128] = append(channels[id/128], tickNote{id % 128, v.program, v.tick, tick})
				}
			}
		}
		active := 0
		for _, notes := range channels {
			if len(notes) > 0 {
				active++
			}
		}
		for ch, notes := range channels {
			if len(notes) == 0 {
				continue
			}
			label := name
			if label == "" {
				label = fmt.Sprintf("Партия %d", len(parts)+1)
			}
			if active > 1 {
				label += fmt.Sprintf(" · канал %d", ch+1)
			}
			parts = append(parts, rawPart{label, notes})
		}
	}
	if len(parts) == 0 {
		return s, errors.New("В файле нет мелодических нот для пения.")
	}
	sort.SliceStable(tempos, func(i, j int) bool { return tempos[i].tick < tempos[j].tick })
	for i := 1; i < len(tempos); i++ {
		p := tempos[i-1]
		tempos[i].sec = p.sec + float64(tempos[i].tick-p.tick)*float64(p.us)/(1e6*float64(div))
	}
	seconds := func(t int64) float64 {
		i := sort.Search(len(tempos), func(i int) bool { return tempos[i].tick > t }) - 1
		p := tempos[i]
		return p.sec + float64(t-p.tick)*float64(p.us)/(1e6*float64(div))
	}
	initial := sort.Search(len(tempos), func(i int) bool { return tempos[i].tick > 0 }) - 1
	s.BPM = max(1, int(math.Round(6e7/float64(tempos[initial].us))))
	for _, p := range parts {
		part := Part{Name: p.name}
		sort.SliceStable(p.notes, func(i, j int) bool { return p.notes[i].start < p.notes[j].start })
		multiProgram := false
		for _, n := range p.notes {
			if n.program != p.notes[0].program {
				multiProgram = true
				break
			}
		}
		for _, n := range p.notes {
			note := Note{Pitch: n.pitch, Start: seconds(n.start), End: seconds(n.end)}
			if multiProgram {
				note.Program = n.program + 1
			}
			part.Notes = append(part.Notes, note)
			s.Duration = math.Max(s.Duration, note.End)
		}
		s.Parts = append(s.Parts, part)
	}
	return s, nil
}
