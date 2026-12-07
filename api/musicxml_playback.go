package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Every staff follows the same bar boundaries and repeat signs.
func conductorBars(m movement) []bar {
	var bars []bar
	for _, part := range m.tracks {
		for i, b := range part.bars {
			if i == len(bars) {
				bars = append(bars, bar{})
			}
			dst := &bars[i]
			dst.length = math.Max(dst.length, b.length)
			dst.nominal = math.Max(dst.nominal, b.nominal)
			dst.tempos = append(dst.tempos, b.tempos...)
			dst.marks = append(dst.marks, b.marks...)
			if dst.meter == "" {
				dst.meter = b.meter
			}
			dst.forward = dst.forward || b.forward
			dst.backward = max(dst.backward, b.backward)
			if dst.endingStart == "" {
				dst.endingStart = b.endingStart
			}
			dst.endingStop = dst.endingStop || b.endingStop
		}
	}
	for i := range bars {
		if bars[i].length == 0 {
			bars[i].length = bars[i].nominal
		}
		sort.SliceStable(bars[i].tempos, func(a, b int) bool { return bars[i].tempos[a].beat < bars[i].tempos[b].beat })
	}
	return bars
}

func endingPasses(value string) (map[int]bool, bool) {
	result := make(map[int]bool)
	for _, item := range strings.Split(value, ",") {
		first, last, ranged := strings.Cut(strings.TrimSpace(item), "-")
		lo, err := strconv.Atoi(strings.TrimSpace(first))
		if err != nil || lo < 1 {
			return nil, false
		}
		hi := lo
		if ranged {
			hi, err = strconv.Atoi(strings.TrimSpace(last))
			if err != nil || hi < lo {
				return nil, false
			}
		}
		if hi > 64 {
			return nil, false
		}
		for pass := lo; pass <= hi; pass++ {
			result[pass] = true
		}
	}
	return result, true
}

type repeatSpan struct{ start, end, times int }

func barOrder(bars []bar) ([]int, error) {
	printed := make([]int, len(bars))
	for i := range bars {
		printed[i] = i
	}
	starts := make([][]repeatSpan, len(bars))
	endings := make([]map[int]bool, len(bars))
	var open []int
	var ending map[int]bool
	implicit := 0
	hasRepeats := false
	hasNavigation := false
	segnos, codas := map[string]int{}, map[string]int{}
	for i, b := range bars {
		for _, m := range b.marks {
			if m.Segno != "" {
				segnos[m.Segno] = i
			}
			if m.Coda != "" {
				codas[m.Coda] = i
			}
			if m.DaCapo == "yes" || m.DalSegno != "" {
				hasNavigation = true
			}
		}
		if b.forward {
			open = append(open, i)
		}
		if b.endingStart != "" {
			var ok bool
			ending, ok = endingPasses(b.endingStart)
			if !ok {
				return printed, nil
			}
		}
		endings[i] = ending
		if b.endingStop {
			ending = nil
		}
		if b.backward > 0 {
			hasRepeats = true
			start := implicit
			if len(open) > 0 {
				start = open[len(open)-1]
				open = open[:len(open)-1]
			}
			if start > i {
				return printed, nil
			}
			starts[start] = append(starts[start], repeatSpan{start, i, b.backward})
			implicit = i + 1
		}
	}
	// Incomplete optical repeat marks have no reliable jump destination.
	if len(open) > 0 || (!hasRepeats && !hasNavigation) {
		return printed, nil
	}
	type frame struct {
		repeatSpan
		pass int
	}
	var stack []frame
	lastPass := 1
	order := make([]int, 0, len(bars))
	active := map[int]bool{}
	reprise := false
	for pc, visits := 0, 0; pc < len(bars); visits++ {
		if visits >= 120000 {
			return nil, errLargeScore
		}
		for i := len(starts[pc]) - 1; i >= 0; i-- {
			span := starts[pc][i]
			if !reprise && !active[span.end] {
				stack = append(stack, frame{span, 1})
				active[span.end] = true
			}
		}
		pass := lastPass
		if len(stack) > 0 {
			pass = stack[len(stack)-1].pass
		}
		if endings[pc] == nil || endings[pc][pass] {
			order = append(order, pc)
			next := pc + 1
			for _, m := range bars[pc].marks {
				if reprise {
					if m.Fine != "" {
						return order, nil
					}
					if dest, ok := codas[m.ToCoda]; ok && dest > pc {
						next = dest
						break
					}
				} else if m.DaCapo == "yes" {
					next = 0
					reprise = true
					break
				} else if dest, ok := segnos[m.DalSegno]; ok && dest <= pc {
					next = dest
					reprise = true
					break
				}
			}
			if next != pc+1 {
				stack = nil
				lastPass = 2
				pc = next
				continue
			}
		}
		if len(stack) > 0 {
			f := &stack[len(stack)-1]
			if f.end == pc {
				if f.pass < f.times {
					f.pass++
					pc = f.start
					continue
				}
				lastPass = f.pass
				delete(active, f.end)
				stack = stack[:len(stack)-1]
			}
		}
		pc++
	}
	return order, nil
}

type tieKey struct {
	pitch        int
	voice, staff string
}

func appendBarNotes(part *Part, b bar, beat float64, ties map[tieKey]int, total *int) error {
	for _, n := range b.notes {
		*total++
		if *total > maxScoreNotes {
			return errLargeScore
		}
		start, end := beat+n.Start, beat+n.End
		key := tieKey{n.Pitch, n.Voice, n.Staff}
		index, connected := ties[key]
		if n.tieStop && connected && math.Abs(part.Notes[index].End-start) < 1e-7 {
			part.Notes[index].End = end
		} else {
			index = len(part.Notes)
			note := n.Note
			note.Start, note.End = start, end
			part.Notes = append(part.Notes, note)
		}
		if n.tieStart {
			ties[key] = index
		} else {
			delete(ties, key)
		}
	}
	return nil
}

func appendMovement(ctx context.Context, s *Score, m movement, offset float64, first bool, total *int) (float64, error) {
	bars := conductorBars(m)
	order, err := barOrder(bars)
	if err != nil {
		return 0, err
	}
	before := make([]int, len(m.tracks))
	ties := make([]map[tieKey]int, len(m.tracks))
	for i, track := range m.tracks {
		if i == len(s.Parts) {
			name := track.name
			if name == "" {
				name = fmt.Sprintf("Партия %d", i+1)
			}
			s.Parts = append(s.Parts, Part{Name: name})
		}
		before[i] = len(s.Parts[i].Notes)
		ties[i] = make(map[tieKey]int)
	}
	bpm := 120.0
	entrance := make([]float64, len(bars))
	for i, b := range bars {
		entrance[i] = bpm
		for _, t := range b.tempos {
			bpm = t.bpm
		}
	}
	tempos := []tempoPoint{{bpm: 120}}
	var beat float64
	previous := -1
	for step, i := range order {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		b := bars[i]
		if first && step == 0 && b.meter != "" {
			s.Meter = b.meter
		}
		if i != previous+1 {
			tempos = append(tempos, tempoPoint{beat: beat, bpm: entrance[i]})
		}
		for _, t := range b.tempos {
			t.beat += beat
			tempos = append(tempos, t)
		}
		for p, track := range m.tracks {
			if i < len(track.bars) {
				if err := appendBarNotes(&s.Parts[p], track.bars[i], beat, ties[p], total); err != nil {
					return 0, err
				}
			}
		}
		previous = i
		beat += b.length
	}
	sort.SliceStable(tempos, func(i, j int) bool { return tempos[i].beat < tempos[j].beat })
	for i := 1; i < len(tempos); i++ {
		p := tempos[i-1]
		tempos[i].seconds = p.seconds + (tempos[i].beat-p.beat)*60/p.bpm
	}
	tempoAt := func(beat float64) tempoPoint {
		return tempos[sort.Search(len(tempos), func(i int) bool { return tempos[i].beat > beat })-1]
	}
	seconds := func(beat float64) float64 { t := tempoAt(beat); return t.seconds + (beat-t.beat)*60/t.bpm }
	if first {
		s.BPM = max(1, int(math.Round(tempoAt(0).bpm)))
	}
	for i, start := range before {
		notes := s.Parts[i].Notes[start:]
		sort.SliceStable(notes, func(i, j int) bool { return notes[i].Start < notes[j].Start })
		for j := range notes {
			n := &notes[j]
			n.Start = offset + seconds(n.Start)
			n.End = offset + seconds(n.End)
			s.Duration = math.Max(s.Duration, n.End)
		}
	}
	return seconds(beat), nil
}
