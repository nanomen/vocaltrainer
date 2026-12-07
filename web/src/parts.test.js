import test from 'node:test';
import assert from 'node:assert/strict';
import { practiceParts } from './parts.js';

test('written voices keep their rests and crossed pitches', () => {
  const note = (staff, voice, pitch, start, end) => ({ staff, voice, pitch, start, end });
  const upper = note('1', '1', 66, 0, 3), afterRest = note('1', '1', 62, 4, 5);
  const crossing = note('1', '2', 72, 2, 4), bass = note('2', '5', 42, 0, 5);
  const piano = { name: 'Piano', notes: [bass, upper, crossing, afterRest] };
  const options = practiceParts({ parts: [piano] });
  assert.deepEqual(options.map(p => p.notes), [[upper, afterRest], [crossing], [upper, crossing, afterRest], [bass], piano.notes]);
  assert.equal(options[0].name, 'Piano · стан 1 · голос 1');
  assert.equal(options.at(-1).name, 'Piano · вся партия');
});

test('previously saved parts still play as stored', () => {
  const part = { name: 'Альт', notes: [{ pitch: 65, start: 0, end: 1 }] };
  assert.deepEqual(practiceParts({ parts: [part] }), [part]);
});

test('a MIDI channel with program changes can be rehearsed by instrument', () => {
  const a = { program: 41, pitch: 60, start: 0, end: 2 };
  const b = { program: 53, pitch: 64, start: 1, end: 3 };
  const part = { name: 'Дорожка', notes: [a, b] };
  const choices = practiceParts({ parts: [part] });
  assert.deepEqual(choices.map(c => c.notes), [[a], [b], [a, b]]);
});
