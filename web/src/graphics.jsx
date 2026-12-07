import React, { useEffect, useLayoutEffect, useRef } from 'react';
import { clock, overlapping, pitchName } from './audio';

export function Logo({ small = false }) {
  return (
    <span className={'brand-icon' + (small ? ' small' : '')} aria-hidden="true">
      {[9, 18, 25, 14, 7].map((h, i) => (
        <i key={i} style={{ height: h }} />
      ))}
    </span>
  );
}
export function Artwork({ id = 'ode', mini = false }) {
  return (
    <div
      className={
        'artwork art-' +
        (id === 'frere' ? 'gold' : id === 'scale' ? 'sage' : 'orange') +
        (mini ? ' mini' : '')
      }
      role="img"
      aria-label="Обложка с виниловой пластинкой"
    >
      <div className="jacket-rays" />
      <div className="jacket-band" />
      <div className="vinyl">
        <i />
      </div>
      <div className="jacket-mark">
        <b />
        <b />
        <b />
      </div>
    </div>
  );
}
function useCanvas(draw) {
  const ref = useRef(null),
    render = useRef(draw);
  render.current = draw;
  const redraw = () => {
    const c = ref.current;
    if (!c) return;
    const { width: w, height: h } = c.getBoundingClientRect();
    if (!w || !h) return;
    const dpr = Math.min(3, window.devicePixelRatio || 1);
    if (c.width !== Math.round(w * dpr) || c.height !== Math.round(h * dpr)) {
      c.width = Math.round(w * dpr);
      c.height = Math.round(h * dpr);
    }
    const ctx = c.getContext('2d');
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    render.current(ctx, w, h);
  };
  useLayoutEffect(redraw);
  useEffect(() => {
    const ro = new ResizeObserver(redraw);
    ro.observe(ref.current);
    document.fonts?.ready.then(redraw);
    return () => ro.disconnect();
  }, []);
  return ref;
}
export function SoundPrint() {
  const ref = useCanvas((c, w, h) => {
    const lines = 31;
    for (let i = 0; i < lines; i++) {
      const t = i / (lines - 1);
      c.beginPath();
      for (let x = 0; x <= w + 1; x += 2) {
        const u = x / w;
        const envelope = Math.sin((Math.min(1, u * 1.07) * Math.PI) / 2);
        const wave =
          Math.sin(u * 7.8 - 1.7 + t * 2.8) * (0.1 + 0.25 * u) +
          Math.sin(u * 11.8 - 4 + t * 0.7) * 0.09;
        const y = h * (0.51 + (t - 0.5) * 0.46 * envelope + wave * envelope);
        if (x === 0) c.moveTo(x, y);
        else c.lineTo(x, y);
      }
      c.strokeStyle =
        'rgba(205,124,79,' + (0.32 + 0.26 * Math.sin(t * Math.PI)) + ')';
      c.lineWidth = 0.85;
      c.stroke();
    }
  });
  return <canvas ref={ref} className="sound-print" aria-hidden="true" />;
}
export function NotePlot({
  notes,
  index,
  time,
  shift,
  bpm,
  trace,
  playing,
  duration,
  onSeek,
}) {
  const span = (60 / bpm) * 12,
    start = Math.min(
      Math.floor((time + 1e-6) / span) * span,
      Math.max(0, Math.ceil(duration / span - 1e-6) - 1) * span,
    );
  const refs = useRef({});
  const ref = useCanvas((c, w, h) => {
    const left = 43,
      right = 15,
      top = 27,
      base = h - 30,
      inner = w - left - right;
    refs.current = { left, inner };
    const shown = overlapping(notes, index, start, start + span);
    const pitches = shown.map((n) => n.pitch + shift);
    let low = pitches.length ? Math.min(...pitches) : 60,
      high = pitches.length ? Math.max(...pitches) : 67;
    low = Math.min(low, high - 5) - 2;
    high += 2;
    const dy = (base - top) / (high - low + 1),
      y = (p) => top + (high - p + 0.5) * dy;
    const x = (t) => left + ((t - start) / span) * inner;
    c.font = '10px "Inter", sans-serif';
    c.textBaseline = 'middle';
    for (let p = low; p <= high; p++) {
      const isWhite = [0, 2, 4, 5, 7, 9, 11].includes((p + 120) % 12);
      if (!isWhite && !pitches.includes(p)) continue;
      const yy = y(p);
      c.beginPath();
      c.moveTo(left, yy + 0.5);
      c.lineTo(w - right, yy + 0.5);
      c.strokeStyle = 'rgba(223,225,214,.075)';
      c.stroke();
      if (dy >= 10 || p % 2 === 0) {
        c.fillStyle = '#b4b6b1';
        c.textAlign = 'right';
        const names = [
          'C',
          'C♯',
          'D',
          'D♯',
          'E',
          'F',
          'F♯',
          'G',
          'G♯',
          'A',
          'A♯',
          'B',
        ];
        c.fillText(
          names[(p + 120) % 12] + (Math.floor(p / 12) - 1),
          left - 11,
          yy,
        );
      }
    }
    for (let b = 0; b <= 12; b++) {
      const xx = left + (inner * b) / 12;
      c.beginPath();
      c.moveTo(xx, top - 5);
      c.lineTo(xx, base + 2);
      c.strokeStyle =
        b % 3 === 0 ? 'rgba(230,233,222,.13)' : 'rgba(230,233,222,.065)';
      c.setLineDash(b % 3 === 0 ? [] : [2, 4]);
      c.stroke();
      c.setLineDash([]);
    }
    c.fillStyle = '#999e95';
    c.textAlign = 'center';
    c.font = '10px "Inter",sans-serif';
    const interval = Math.max(1, Math.round(span / (w < 450 ? 4 : 7)));
    for (
      let sec = Math.ceil(start / interval) * interval;
      sec < start + span - 0.12;
      sec += interval
    ) {
      c.fillText(clock(sec), x(sec) + 4, h - 14);
    }
    c.save();
    c.beginPath();
    c.rect(left, top - 10, inner, base - top + 20);
    c.clip();
    shown.forEach((n) => {
      const a = x(n.start) + 2,
        b = x(n.end) - 2,
        yy = y(n.pitch + shift),
        barHeight = Math.max(6, Math.min(18, dy * 1.16)),
        width = Math.max(2, b - a);
      c.fillStyle = '#f5a26e';
      if (playing && time >= n.start && time < n.end) c.fillStyle = '#ffbd8e';
      c.beginPath();
      c.roundRect(
        a,
        yy - barHeight / 2,
        width,
        barHeight,
        Math.min(4, width / 2),
      );
      c.fill();
      if (width > 27 && barHeight >= 12) {
        c.font = '600 10px "Inter",sans-serif';
        c.fillStyle = '#583920';
        c.textAlign = 'center';
        c.fillText(pitchName(n.pitch + shift, false, shift % 12 === 0 ? n.step : undefined), a + width / 2, yy + 0.7);
      }
    });
    c.beginPath();
    c.strokeStyle = '#a6d6ba';
    c.lineWidth = 2.4;
    c.lineJoin = 'round';
    let last = -1;
    for (const v of trace) {
      if (v.t < start || v.t > start + span) continue;
      const xx = x(v.t),
        yy = y(v.p);
      if (last < 0 || v.t - last > 0.16 || v.t < last) c.moveTo(xx, yy);
      else c.lineTo(xx, yy);
      last = v.t;
    }
    c.stroke();
    c.restore();
    const xx = Math.min(w - right, Math.max(left, x(time)));
    c.strokeStyle = '#fc9c69';
    c.lineWidth = 1.5;
    c.beginPath();
    c.moveTo(xx, 11);
    c.lineTo(xx, base + 2);
    c.stroke();
    c.lineWidth = 1;
    c.fillStyle = '#ffa778';
    c.beginPath();
    c.moveTo(xx - 4.5, 8);
    c.lineTo(xx + 4.5, 8);
    c.lineTo(xx + 4.5, 13);
    c.lineTo(xx, 18);
    c.lineTo(xx - 4.5, 13);
    c.closePath();
    c.fill();
  });
  return (
    <canvas
      className="note-plot"
      ref={ref}
      role="img"
      aria-label="Нотная дорожка. Эталонные ноты партии и линия вашего голоса"
      onPointerDown={(e) => {
        const r = e.currentTarget.getBoundingClientRect(),
          { left, inner } = refs.current;
        onSeek(
          Math.max(
            0,
            Math.min(
              duration,
              start + ((e.clientX - r.left - left) / inner) * span,
            ),
          ),
        );
      }}
    />
  );
}
export function Gauge({ cents }) {
  const ref = useCanvas((c, w, h) => {
    const cx = w / 2,
      radius = Math.min(w * 0.393, h - 0.8),
      cy = h - 1,
      segments = 41;
    for (let i = 0; i < segments; i++) {
      const angle = Math.PI + (Math.PI * i) / (segments - 1);
      const inner = radius - (i % 5 === 0 ? 17 : 12);
      c.strokeStyle =
        i < 11 || i > 29 ? '#eeb397' : i < 17 || i > 23 ? '#e2d7ae' : '#98b99e';
      c.lineWidth = 3.6;
      c.lineCap = 'round';
      c.beginPath();
      c.moveTo(
        cx + (radius - 3) * Math.cos(angle),
        cy + (radius - 3) * Math.sin(angle),
      );
      c.lineTo(cx + inner * Math.cos(angle), cy + inner * Math.sin(angle));
      c.stroke();
    }
    const a =
      Math.PI * 1.5 +
      ((cents == null ? 0 : Math.max(-50, Math.min(50, cents))) / 50) *
        Math.PI *
        0.5;
    c.fillStyle = '#393b35';
    c.beginPath();
    c.moveTo(
      cx + (radius - 21) * Math.cos(a),
      cy + (radius - 21) * Math.sin(a),
    );
    c.lineTo(
      cx + (radius - 32) * Math.cos(a - 0.053),
      cy + (radius - 32) * Math.sin(a - 0.053),
    );
    c.lineTo(
      cx + (radius - 32) * Math.cos(a + 0.053),
      cy + (radius - 32) * Math.sin(a + 0.053),
    );
    c.fill();
  });
  return (
    <div className="gauge">
      <canvas ref={ref} aria-hidden="true" />
      <div className="gauge-reading">
        <strong>
          {cents == null ? '—' : (cents > 0 ? '+' : '') + Math.round(cents)}
        </strong>
        <span>центов</span>
      </div>
    </div>
  );
}
