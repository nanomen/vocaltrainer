export const hz = (pitch) => 440 * 2 ** ((pitch - 69) / 12);
export const solfege = [
  'До',
  'До♯',
  'Ре',
  'Ре♯',
  'Ми',
  'Фа',
  'Фа♯',
  'Соль',
  'Соль♯',
  'Ля',
  'Ля♯',
  'Си',
];
const naturalPitch = { C: 0, D: 2, E: 4, F: 5, G: 7, A: 9, B: 11 };

export function pitchName(pitch, octave = true, step) {
  if (pitch == null || !Number.isFinite(pitch)) return '—';
  const p = Math.round(pitch);
  const natural = naturalPitch[step];
  if (typeof natural === 'number') {
    const alter = (((p - natural + 6) % 12 + 12) % 12) - 6;
    if (Math.abs(alter) <= 2) {
      const accidental = (alter < 0 ? '♭' : '♯').repeat(Math.abs(alter));
      return solfege[natural] + accidental + (octave ? Math.floor((p - alter) / 12) - 1 : '');
    }
  }
  return solfege[((p % 12) + 12) % 12] + (octave ? Math.floor(p / 12) - 1 : '');
}
export function clock(seconds) {
  const s = Math.max(0, Math.floor(seconds || 0));
  return Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0');
}
// Find the first note whose start is at or beyond a position.
export function lowerBound(notes, time) {
  let a = 0,
    b = notes.length;
  while (a < b) {
    const m = (a + b) >>> 1;
    if (notes[m].start < time) a = m + 1;
    else b = m;
  }
  return a;
}
export function makeIndex(notes) {
  let end = 0;
  return notes.map((n) => (end = Math.max(end, n.end)));
}
export function overlapping(notes, ends, lo, hi) {
  let a = 0,
    b = ends.length;
  while (a < b) {
    const m = (a + b) >>> 1;
    if (ends[m] <= lo) a = m + 1;
    else b = m;
  }
  return notes.slice(a, lowerBound(notes, hi)).filter((n) => n.end > lo);
}

export class Player {
  ctx = null;
  active = false;
  nodes = new Set();
  volume = 0.65;
  async ready() {
    if (!this.ctx) {
      const Type = window.AudioContext || window.webkitAudioContext;
      if (!Type)
        throw new Error('Браузер не поддерживает воспроизведение звука.');
      this.ctx = new Type();
      this.master = this.ctx.createGain();
      this.master.gain.value = this.volume;
      this.master.connect(this.ctx.destination);
    }
    await this.ctx.resume();
  }
  setVolume(v) {
    this.volume = v;
    if (this.master)
      this.master.gain.setTargetAtTime(v, this.ctx.currentTime, 0.012);
  }
  time() {
    return this.active
      ? Math.min(
          this.duration,
          this.offset +
            Math.max(0, this.ctx.currentTime - this.when) * this.rate,
        )
      : this.offset || 0;
  }
  stop() {
    const t = this.time();
    clearInterval(this.timer);
    this.active = false;
    this.offset = t;
    for (const osc of this.nodes) {
      try {
        osc.stop();
      } catch {}
    }
    this.nodes.clear();
    return t;
  }
  start(notes, index, duration, offset, rate, shift) {
    this.stop();
    Object.assign(this, { duration, offset, rate });
    this.when = this.ctx.currentTime + 0.04;
    this.active = true;
    let next = lowerBound(notes, offset);
    const sound = (n) => {
      const at = Math.max(
        this.ctx.currentTime,
        this.when + (Math.max(offset, n.start) - offset) / rate,
      );
      const end = this.when + (n.end - offset) / rate;
      if (end <= at + 0.003) return;
      const osc = this.ctx.createOscillator(),
        gain = this.ctx.createGain();
      osc.type = 'triangle';
      osc.frequency.value = hz(n.pitch + shift);
      gain.gain.setValueAtTime(0, at);
      gain.gain.linearRampToValueAtTime(0.23, Math.min(at + 0.014, end));
      gain.gain.exponentialRampToValueAtTime(0.11, Math.min(at + 0.22, end));
      gain.gain.setTargetAtTime(
        0.0001,
        Math.max(at + 0.002, end - 0.027),
        0.01,
      );
      osc.connect(gain);
      gain.connect(this.master);
      osc.start(at);
      osc.stop(end + 0.02);
      this.nodes.add(osc);
      osc.onended = () => {
        this.nodes.delete(osc);
        osc.disconnect();
        gain.disconnect();
      };
    };
    overlapping(notes, index, offset, offset).forEach(sound);
    const schedule = () => {
      const until = this.time() + 0.13 * rate;
      while (next < notes.length && notes[next].start <= until) {
        sound(notes[next]);
        next++;
      }
    };
    schedule();
    this.timer = setInterval(schedule, 30);
  }
}

// YIN's cumulative mean-normalized difference function, with a sub-sample lag estimate.
export function detectPitch(input, sampleRate) {
  let energy = 0;
  for (const x of input) energy += x * x;
  const rms = Math.sqrt(energy / input.length);
  if (rms < 0.006) return { rms, pitch: null };
  const stride = Math.max(1, Math.floor(sampleRate / 15000)),
    rate = sampleRate / stride;
  const max = Math.min(
    Math.floor(rate / 60),
    Math.floor(input.length / (2 * stride)) - 1,
  );
  const min = Math.max(2, Math.floor(rate / 1200)),
    diff = new Float64Array(max + 1);
  const count = Math.floor(input.length / stride) - max;
  let sum = 0;
  for (let lag = 1; lag <= max; lag++) {
    let d = 0;
    for (let i = 0; i < count; i++) {
      const v = input[i * stride] - input[(i + lag) * stride];
      d += v * v;
    }
    sum += d;
    diff[lag] = sum ? (d * lag) / sum : 1;
    if (lag > min + 1 && diff[lag - 1] < 0.14 && diff[lag] > diff[lag - 1]) {
      const center = lag - 1,
        left = diff[center - 1],
        mid = diff[center],
        right = diff[lag];
      const adjusted =
        center + (left - right) / (2 * (left - 2 * mid + right) || 1);
      return { rms, pitch: 69 + 12 * Math.log2(rate / adjusted / 440) };
    }
  }
  return { rms, pitch: null };
}
export async function openMic(onSample) {
  if (!navigator.mediaDevices?.getUserMedia)
    throw new Error(
      'Для микрофона откройте приложение по HTTPS или на localhost.',
    );
  const Audio = window.AudioContext || window.webkitAudioContext;
  const ctx = new Audio();
  let stream;
  try {
    await ctx.resume();
    stream = await navigator.mediaDevices.getUserMedia({
      audio: {
        echoCancellation: false,
        noiseSuppression: false,
        autoGainControl: false,
      },
    });
    const source = ctx.createMediaStreamSource(stream),
      analyser = ctx.createAnalyser();
    analyser.fftSize = 4096;
    source.connect(analyser);
    const buffer = new Float32Array(analyser.fftSize);
    const sample = () => {
      analyser.getFloatTimeDomainData(buffer);
      onSample(detectPitch(buffer, ctx.sampleRate));
    };
    const timer = setInterval(sample, 50);
    return {
      stream,
      close() {
        clearInterval(timer);
        stream.getTracks().forEach((t) => t.stop());
        ctx.close().catch(() => {});
      },
    };
  } catch (e) {
    stream?.getTracks().forEach((t) => t.stop());
    ctx.close().catch(() => {});
    throw e;
  }
}
