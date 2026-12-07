import test from 'node:test';
import assert from 'node:assert/strict';
import { pitchName, detectPitch, hz } from './audio.js';

test('recognizes signed sub-semitone deviations across the vocal range', () => {
  for (const sampleRate of [44100, 48000]) {
    for (const expected of [40.05, 52.4, 63.68, 69, 80.7]) {
      const freq = hz(expected);
      const samples = Float32Array.from({ length: 4096 }, (_, i) => {
        const phase = (2 * Math.PI * freq * i) / sampleRate;
        return 0.3 * Math.sin(phase) + 0.22 * Math.sin(phase * 2);
      });
      const { pitch } = detectPitch(samples, sampleRate);
      assert.ok(Math.abs(pitch - expected) < 0.05);
    }
  }
  assert.equal(detectPitch(new Float32Array(4096), 44100).pitch, null);
});

test('pitch labels follow written flats, including across the octave boundary', () => {
  assert.equal(pitchName(66, true, 'G'), 'Соль♭4');
  assert.equal(pitchName(59, true, 'C'), 'До♭4');
  assert.equal(pitchName(60, true, 'B'), 'Си♯3');
  assert.equal(pitchName(66), 'Фа♯4');
});
