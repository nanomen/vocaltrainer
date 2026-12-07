// Keep every line on the score's original time axis, including its rests.
const byNumber = new Intl.Collator('ru', { numeric: true }).compare;

export function practiceParts(score) {
  if (!score) return [];
  const choices = [];
  for (const part of score.parts) {
    if (part.notes.some(note => note.program)) {
      const instruments = new Map();
      for (const note of part.notes) {
        if (!instruments.has(note.program)) instruments.set(note.program, []);
        instruments.get(note.program).push(note);
      }
      for (const [program, notes] of instruments) {
        choices.push({ name: `${part.name} · тембр MIDI ${program}`, notes });
      }
      choices.push({ ...part, name: `${part.name} · вся партия` });
      continue;
    }

    const staves = new Map();
    for (const note of part.notes) {
      const staff = note.staff || '1';
      const voice = note.voice || '1';
      if (!staves.has(staff)) staves.set(staff, { notes: [], voices: new Map() });
      const group = staves.get(staff);
      group.notes.push(note);
      if (!group.voices.has(voice)) group.voices.set(voice, []);
      group.voices.get(voice).push(note);
    }
    if (staves.size <= 1 && (staves.values().next().value?.voices.size || 0) <= 1) {
      choices.push(part);
      continue;
    }
    for (const staff of [...staves.keys()].sort(byNumber)) {
      const { notes, voices } = staves.get(staff);
      const label = staves.size > 1 ? `${part.name} · стан ${staff}` : part.name;
      for (const voice of [...voices.keys()].sort(byNumber)) {
        choices.push({
          name: voices.size > 1 ? `${label} · голос ${voice}` : label,
          notes: voices.get(voice),
        });
      }
      if (voices.size > 1 && staves.size > 1) {
        choices.push({ name: `${label} · все голоса`, notes });
      }
    }
    choices.push({ ...part, name: `${part.name} · вся партия` });
  }
  return choices;
}
