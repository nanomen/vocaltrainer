package main

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// Two simultaneous vocal parts with a tempo change halfway through a held note.
func TestVocalPartsAndTempo(t *testing.T) {
	var midi bytes.Buffer
	midi.Write([]byte{'M', 'T', 'h', 'd', 0, 0, 0, 6, 0, 1, 0, 2, 0, 96})
	for _, track := range [][]byte{
		{0, 0xff, 0x51, 3, 7, 0xa1, 0x20, 96, 0xff, 0x51, 3, 0x0f, 0x42, 0x40, 0, 0xff, 0x2f, 0},
		{0, 0x90, 64, 90, 0, 0x91, 52, 90, 0, 0x99, 36, 80, 0x81, 64, 0x80, 64, 0, 0, 0x81, 52, 0, 0, 0xff, 0x2f, 0},
	} {
		midi.WriteString("MTrk")
		binary.Write(&midi, binary.BigEndian, uint32(len(track)))
		midi.Write(track)
	}
	s, err := parseMIDI(midi.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if s.BPM != 120 || len(s.Parts) != 2 || s.Duration != 1.5 {
		t.Fatalf("unexpected result: %+v", s)
	}
	for _, p := range s.Parts {
		if len(p.Notes) != 1 || p.Notes[0].End != 1.5 {
			t.Fatalf("bad part: %+v", p)
		}
	}
	for i := 0; i < midi.Len(); i++ {
		if _, err := parseMIDI(midi.Bytes()[:i]); err == nil {
			t.Fatalf("truncated MIDI accepted at byte %d", i)
		}
	}
}
