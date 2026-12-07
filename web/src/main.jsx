import React, { useEffect, useMemo, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import {
  AudioLines,
  AudioWaveform,
  Check,
  ChevronDown,
  ChevronRight,
  CircleHelp,
  Clock3,
  Headphones,
  Library,
  LoaderCircle,
  Mic,
  MicOff,
  Music2,
  Pause,
  Play,
  Repeat2,
  RotateCcw,
  Search,
  ShieldCheck,
  SlidersHorizontal,
  Target,
  Timer,
  Upload,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react';
import { Artwork, Gauge, Logo, NotePlot, SoundPrint } from './graphics';
import {
  clock,
  makeIndex,
  openMic,
  overlapping,
  pitchName,
  Player,
} from './audio';
import { practiceParts } from './parts';
import { savedScores, saveScore } from './library';
import { Dialog, HelpDialog, ImportDialog } from './dialogs';
import './style.css';

const WaveArt = React.memo(SoundPrint);
const blankMeter = { rms: 0, pitch: null };
function IconButton({ label, active = false, children, ...props }) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      className={'icon-btn' + (active ? ' is-active' : '')}
      {...props}
    >
      {children}
    </button>
  );
}
function App() {
  const [catalog, setCatalog] = useState([]),
    [id, setId] = useState('ode'),
    [page, setPage] = useState('practice'),
    [dialog, setDialog] = useState(''),
    [query, setQuery] = useState('');
  const [part, setPart] = useState(0),
    [speed, setSpeed] = useState(1),
    [shift, setShift] = useState(0),
    [volume, setVolume] = useState(0.65),
    [loop, setLoop] = useState(false);
  const [time, setTime] = useState(0),
    [playing, setPlaying] = useState(false),
    [mic, setMic] = useState('off'),
    [meter, setMeter] = useState(blankMeter);
  const [micErr, setMicErr] = useState(''),
    [notice, setNotice] = useState(''),
    [bootErr, setBootErr] = useState(''),
    [result, setResult] = useState(null);
  const player = useRef(new Player()),
    microphone = useRef(null),
    micRequest = useRef(0),
    trace = useRef([]),
    stats = useRef({ heard: 0, good: 0 }),
    current = useRef({}),
    pending = useRef(false);
  const score = catalog.find((s) => s.id === id) || catalog[0],
    parts = useMemo(() => practiceParts(score), [score]),
    notes = parts[part]?.notes || [],
    index = useMemo(() => makeIndex(notes), [notes]);
  const noteAt = (t) => overlapping(notes, index, t, t + 0.000001)
    .reduce((highest, n) => !highest || n.pitch > highest.pitch ? n : highest, null);
  const targetAt = (t) => {
    const note = noteAt(t);
    return note ? note.pitch + shift : null;
  };
  const currentNote = noteAt(time);
  const currentTarget = currentNote ? currentNote.pitch + shift : null;
  const writtenStep = shift % 12 === 0 ? currentNote?.step : undefined;
  const target =
    mic === 'on' && meter.pitch != null && currentTarget != null
      ? 100 * (meter.pitch - currentTarget)
      : null;
  current.current = { score, notes, index, speed, shift, loop, time, targetAt };
  async function boot() {
    setBootErr('');
    try {
      const res = await fetch('/api/demos');
      if (!res.ok) throw Error();
      const demos = await res.json();
      const saved = await savedScores().catch(() => []);
      setCatalog([...demos, ...saved]);
    } catch {
      setBootErr('Не удалось открыть библиотеку. Проверьте соединение.');
    }
  }
  useEffect(() => {
    boot();
    function releaseAudio() {
      pause();
      closeMic();
    }
    window.addEventListener('pagehide', releaseAudio);
    return () => {
      window.removeEventListener('pagehide', releaseAudio);
      micRequest.current++;
      player.current.stop();
      microphone.current?.close();
    };
  }, []);
  useEffect(() => {
    player.current.setVolume(volume);
  }, [volume]);
  useEffect(() => {
    if (!notice) return;
    const t = setTimeout(() => setNotice(''), 6500);
    return () => clearTimeout(t);
  }, [notice]);
  useEffect(() => {
    if (!playing) return;
    let frame,
      last = 0;
    function update(stamp) {
      const p = player.current,
        c = current.current;
      if (!p.active) return;
      const t = p.time();
      if (t >= p.duration - 0.001) {
        if (c.loop) {
          trace.current = [];
          p.start(c.notes, c.index, c.score.duration, 0, c.speed, c.shift);
          setTime(0);
        } else {
          p.stop();
          setTime(c.score.duration);
          setPlaying(false);
          setResult({ ...stats.current });
          return;
        }
      } else if (stamp - last >= 30) {
        setTime(t);
        last = stamp;
      }
      frame = requestAnimationFrame(update);
    }
    frame = requestAnimationFrame(update);
    return () => cancelAnimationFrame(frame);
  }, [playing]);
  function resetStats() {
    trace.current = [];
    stats.current = { heard: 0, good: 0 };
    setResult(null);
  }
  function pause() {
    setTime(player.current.stop());
    setPlaying(false);
  }
  async function play() {
    const p = player.current;
    if (p.active) {
      pause();
      return;
    }
    if (pending.current || !score) return;
    pending.current = true;
    try {
      await p.ready();
      const start = time >= score.duration - 0.01 ? 0 : time;
      if (start === 0) resetStats();
      p.start(notes, index, score.duration, start, speed, shift);
      setTime(start);
      setPlaying(true);
    } catch (e) {
      setNotice(e.message || 'Не удалось начать воспроизведение.');
    } finally {
      pending.current = false;
    }
  }
  function seek(t) {
    const p = player.current;
    setResult(null);
    trace.current = trace.current.filter((v) => v.t < t);
    if (p.active) p.start(notes, index, score.duration, t, speed, shift);
    else p.offset = t;
    setTime(t);
  }
  function configure({ rate = speed, trans = shift, partIndex = part }) {
    const p = player.current,
      ns = parts[partIndex].notes,
      t = p.active ? p.time() : time;
    if (p.active) p.start(ns, makeIndex(ns), score.duration, t, rate, trans);
    if (trans !== shift || partIndex !== part) resetStats();
    setSpeed(rate);
    setShift(trans);
    setPart(partIndex);
  }
  function selectScore(s) {
    player.current.stop();
    player.current.offset = 0;
    setPlaying(false);
    setTime(0);
    setPart(0);
    setSpeed(1);
    setShift(0);
    setId(s.id);
    setPage('practice');
    resetStats();
  }
  function nav(p) {
    if (p !== page) {
      if (playing) pause();
      if (p === 'library') closeMic();
      setPage(p);
    }
  }
  async function imported(s, signal) {
    let message =
      s.source === 'Ноты'
        ? 'Ноты распознаны. Прослушайте партию перед репетицией.'
        : 'Партия добавлена в библиотеку.';
    try {
      await saveScore(s);
    } catch {
      message =
        'Партия открыта на эту сессию. Сохранить её в браузере не удалось.';
    }
    if (signal.aborted) return;
    setCatalog((prev) => [...prev.filter((p) => p.id !== s.id), s]);
    selectScore(s);
    setDialog('');
    setNotice(message);
  }
  function closeMic() {
    micRequest.current++;
    microphone.current?.close();
    microphone.current = null;
    setMic('off');
    setMeter(blankMeter);
    setMicErr('');
  }
  async function toggleMic() {
    if (mic === 'pending') return;
    setMicErr('');
    if (microphone.current) {
      closeMic();
      return;
    }
    const request = ++micRequest.current;
    setMic('pending');
    try {
      const input = await openMic((value) => {
        setMeter(value);
        const p = player.current;
        if (p.active && value.pitch != null) {
          const t = p.time(),
            goal = current.current.targetAt(t);
          trace.current.push({ t, p: value.pitch });
          if (trace.current.length > 5000) trace.current.splice(0, 1000);
          if (goal != null) {
            stats.current.heard++;
            if (Math.abs(value.pitch - goal) <= 0.25) stats.current.good++;
          }
        }
      });
      if (request !== micRequest.current) {
        input.close();
        return;
      }
      microphone.current = input;
      setMic('on');
      input.stream.getAudioTracks()[0].onended = () => {
        closeMic();
        setMicErr('Микрофон отключён. Подключите его снова.');
      };
    } catch (e) {
      if (request !== micRequest.current) return;
      setMic('off');
      setMeter(blankMeter);
      setMicErr(
        e.name === 'NotAllowedError'
          ? 'Разрешите доступ к микрофону в настройках сайта и попробуйте снова.'
          : e.name === 'NotFoundError'
            ? 'Микрофон не найден. Подключите устройство и попробуйте снова.'
            : e.name === 'NotReadableError'
              ? 'Микрофон занят. Освободите его и попробуйте снова.'
              : e.message || 'Не удалось включить микрофон.',
      );
    }
  }
  const toneStatus =
    target == null
      ? mic === 'on'
        ? meter.pitch == null
          ? 'Спойте ноту'
          : 'Пауза в партии'
        : 'Ожидание микрофона'
      : Math.abs(target) <= 25
        ? 'Точное попадание'
        : target < 0
          ? 'Пойте чуть выше'
          : 'Пойте чуть ниже';
  function showImport() {
    if (playing) pause();
    setDialog('import');
  }
  return (
    <>
      <header className="topbar">
        <div className="header-inner">
          <a
            href="#practice"
            className="brand"
            onClick={(e) => {
              e.preventDefault();
              nav('practice');
            }}
          >
            <Logo />
            vocaltrainer
          </a>
          <nav aria-label="Основная навигация">
            <button
              onClick={() => nav('practice')}
              aria-current={page === 'practice' ? 'page' : undefined}
              className={page === 'practice' ? 'nav-current' : ''}
            >
              <AudioWaveform />
              Тренажёр
            </button>
            <button
              onClick={() => nav('library')}
              aria-current={page === 'library' ? 'page' : undefined}
              className={page === 'library' ? 'nav-current' : ''}
            >
              <Library />
              Библиотека
            </button>
          </nav>
          <button className="help-link" aria-label="Как заниматься" onClick={() => setDialog('help')}>
            <CircleHelp size={17} />
            <span>Как заниматься</span>
          </button>
        </div>
      </header>
      <main>
        <section className="page-intro">
          <div>
            <h1>
              {page === 'practice' ? 'Вокальный тренажёр' : 'Библиотека партий'}
            </h1>
            <p>
              {page === 'practice'
                ? 'Разучивайте партии и следите за точностью своего голоса.'
                : 'Ваши ноты и готовые мелодии для репетиции.'}
            </p>
          </div>
          <button className="upload-button" onClick={showImport}>
            <Upload size={17} />
            Загрузить ноты
          </button>
        </section>
        {!score ? (
          <div className="loading-card">
            {bootErr ? (
              <>
                <p>{bootErr}</p>
                <button className="soft-btn" onClick={boot}>
                  Повторить
                </button>
              </>
            ) : (
              <LoaderCircle className="spin" />
            )}
          </div>
        ) : page === 'practice' ? (
          <>
            <div className="workspace-grid">
              <div className="left-column">
                <section className="track-card">
                  <div className="track-art">
                    <Artwork id={score.id} />
                  </div>
                  <div className="track-details">
                    <div className="eyebrow">
                      <span className="orange-line" />
                      ТЕКУЩАЯ ПАРТИЯ
                    </div>
                    <h2>{score.title}</h2>
                    <p>{score.composer}</p>
                    <div className="metadata">
                      <span>
                        <Music2 />
                        {Math.round(score.bpm * speed)} BPM
                      </span>
                      <i />
                      <span>{score.meter}</span>
                      <i />
                      <span>
                        <Clock3 />
                        {clock(score.duration / speed)}
                      </span>
                      {parts.length > 1 && (
                        <button
                          className="part-switch"
                          title="Выбрать партию"
                          onClick={() => setDialog('settings')}
                        >
                          {parts[part].name}
                          <ChevronDown size={12} />
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="track-graphic">
                    <WaveArt />
                  </div>
                  <span className="source-pill">
                    <span />
                    {score.source}
                  </span>
                </section>
                {score.warnings?.length > 0 && (
                  <aside className="score-warnings" aria-label="Качество распознавания">
                    {score.warnings.map((warning) => <p key={warning}>{warning}</p>)}
                  </aside>
                )}
                <section className="monitor card">
                  <div className="monitor-head">
                    <div className="section-title">
                      <AudioWaveform className="section-icon" />
                      <h2>Монитор интонации</h2>
                    </div>
                    <div className="legend">
                      <span>
                        <i />
                        Партия
                      </span>
                      <span>
                        <i />
                        Ваш голос
                      </span>
                    </div>
                  </div>
                  <div className="plot-box">
                    <NotePlot
                      notes={notes}
                      index={index}
                      time={time}
                      shift={shift}
                      bpm={score.bpm}
                      trace={trace.current}
                      playing={playing}
                      duration={score.duration}
                      onSeek={seek}
                    />
                  </div>
                  <div className="playback">
                    <div className="timeline">
                      <span>{clock(time / speed)}</span>
                      <input
                        type="range"
                        min="0"
                        max={score.duration}
                        step=".01"
                        value={time}
                        onChange={(e) => seek(+e.target.value)}
                        aria-label="Позиция воспроизведения"
                        style={{
                          '--fill': (time / score.duration) * 100 + '%',
                        }}
                      />
                      <span>{clock(score.duration / speed)}</span>
                    </div>
                    <div className="transport">
                      <button className="play-btn" onClick={play}>
                        {playing ? (
                          <Pause fill="currentColor" />
                        ) : (
                          <Play fill="currentColor" />
                        )}
                        {playing ? 'Пауза' : 'Начать'}
                      </button>
                      <div className="transport-minor">
                        <IconButton
                          label="В начало"
                          onClick={() => {
                            resetStats();
                            seek(0);
                          }}
                        >
                          <RotateCcw />
                        </IconButton>
                        <IconButton
                          label="Повтор партии"
                          aria-pressed={loop}
                          active={loop}
                          onClick={() => setLoop(!loop)}
                        >
                          <Repeat2 />
                        </IconButton>
                      </div>
                      <div className="transport-right">
                        <IconButton
                          label={volume ? 'Выключить звук' : 'Включить звук'}
                          onClick={() => setVolume(volume ? 0 : 0.65)}
                        >
                          {volume ? <Volume2 /> : <VolumeX />}
                        </IconButton>
                        <input
                          className="volume-range"
                          aria-label="Громкость"
                          type="range"
                          min="0"
                          max="1"
                          step=".01"
                          value={volume}
                          onChange={(e) => setVolume(+e.target.value)}
                          style={{ '--fill': volume * 100 + '%' }}
                        />
                        <i className="vertical-rule" />
                        <IconButton
                          label="Параметры репетиции"
                          onClick={() => setDialog('settings')}
                        >
                          <SlidersHorizontal />
                        </IconButton>
                      </div>
                    </div>
                  </div>
                  <div className="monitor-foot">
                    <span
                      className={'state-dot' + (playing ? ' running' : '')}
                    />
                    {target != null && playing
                      ? (target > 0 ? '+' : '') +
                        Math.round(target) +
                        ' ц · ' +
                        toneStatus
                      : result
                        ? 'Репетиция завершена'
                        : playing
                          ? 'Воспроизведение'
                          : time > 0
                            ? 'На паузе'
                            : 'Готов к воспроизведению'}
                    <button
                      title="Изменить скорость"
                      onClick={() => setDialog('settings')}
                    >
                      <Timer size={13} />
                      Скорость {speed.toLocaleString('ru')}×
                      <ChevronDown size={12} />
                    </button>
                  </div>
                </section>
              </div>
              <aside className="right-column">
                <section className="mic-card card">
                  <div className="side-head">
                    <div className="section-title">
                      <Mic className="section-icon" />
                      <h2>Микрофон</h2>
                    </div>
                    <span
                      className={'status-pill' + (mic === 'on' ? ' on' : '')}
                    >
                      <i />
                      {mic === 'on'
                        ? 'Включён'
                        : mic === 'pending'
                          ? 'Доступ…'
                          : 'Выключен'}
                    </span>
                  </div>
                  <div className="level-label">
                    <span>Уровень сигнала</span>
                    <span>
                      {mic === 'on' && meter.rms > 0.0001
                        ? Math.round(20 * Math.log10(meter.rms))
                        : '−∞'}{' '}
                      <small>дБ</small>
                    </span>
                  </div>
                  <div className="level-meter" aria-hidden="true">
                    {Array.from({ length: 36 }, (_, i) => (
                      <b
                        key={i}
                        className={
                          mic === 'on' &&
                          i <
                            Math.max(
                              0,
                              ((20 * Math.log10(meter.rms || 0.00001) + 60) /
                                60) *
                                36,
                            )
                            ? 'lit'
                            : ''
                        }
                      />
                    ))}
                  </div>
                  <button
                    className={'mic-button' + (mic === 'on' ? ' enabled' : '')}
                    disabled={mic === 'pending'}
                    onClick={toggleMic}
                  >
                    {mic === 'pending' ? (
                      <LoaderCircle className="spin" />
                    ) : mic === 'on' ? (
                      <MicOff />
                    ) : (
                      <Mic />
                    )}
                    {mic === 'on'
                      ? 'Отключить микрофон'
                      : mic === 'pending'
                        ? 'Ожидание доступа'
                        : 'Включить микрофон'}
                  </button>
                  {micErr && (
                    <p role="alert" className="mic-error">
                      {micErr}
                    </p>
                  )}
                </section>
                <section className="tuner-card card">
                  <div className="section-title">
                    <Target className="section-icon" />
                    <h2>Точность интонации</h2>
                  </div>
                  <Gauge cents={target} />
                  <div className="gauge-labels">
                    <span>Ниже</span>
                    <span>Точно</span>
                    <span>Выше</span>
                  </div>
                  <div
                    className={'tuner-status' + (target != null ? ' live' : '')}
                  >
                    <i />
                    {toneStatus}
                  </div>
                  <div className="note-readings">
                    <div>
                      <span>Целевая нота</span>
                      <b>{pitchName(currentTarget, true, writtenStep)}</b>
                    </div>
                    <div>
                      <span>Ваш голос</span>
                      <b className={meter.pitch == null ? 'empty' : ''}>
                        {pitchName(meter.pitch, true, Math.round(meter.pitch) === currentTarget ? writtenStep : undefined)}
                      </b>
                    </div>
                  </div>
                </section>
              </aside>
            </div>
            {result && (
              <section className="session-result">
                <Check size={21} />
                <div>
                  <strong>Репетиция завершена</strong>
                  <p>
                    {result.heard
                      ? 'В пределах ±25 центов — ' +
                        Math.round((result.good / result.heard) * 100) +
                        '% времени, когда был слышен голос.'
                      : 'Партия прослушана. Чтобы оценить пение, включите микрофон.'}
                  </p>
                </div>
                <button
                  className="icon-btn"
                  onClick={() => setResult(null)}
                  aria-label="Закрыть итог"
                >
                  <X size={17} />
                </button>
              </section>
            )}
            <section className="tip">
              <span className="tip-icon">
                <Headphones size={21} />
              </span>
              <div>
                <h3>Совет для практики</h3>
                <p>
                  Пойте в наушниках, чтобы микрофон улавливал только ваш голос,
                  а не звук мелодии.
                </p>
              </div>
              <div className="tip-wave" aria-hidden="true">
                {[6, 12, 23, 15, 29, 37, 16, 25, 12, 19, 7].map((h, i) => (
                  <i key={i} style={{ height: h }} />
                ))}
              </div>
            </section>
          </>
        ) : (
          <section className="library-section">
            <div className="library-tools">
              <h2>
                Все партии <span>{catalog.length}</span>
              </h2>
              <label className="search">
                <Search size={16} />
                <input
                  placeholder="Найти партию"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </label>
            </div>
            <div className="library-grid">
              {catalog
                .filter((s) =>
                  (s.title + ' ' + s.composer)
                    .toLowerCase()
                    .includes(query.toLowerCase()),
                )
                .map((s) => (
                  <button
                    className="library-item"
                    key={s.id}
                    onClick={() => selectScore(s)}
                  >
                    <Artwork id={s.id} mini />
                    <div>
                      <small>
                        {s.source} · {s.bpm} BPM
                      </small>
                      <h3>{s.title}</h3>
                      <p>{s.composer}</p>
                    </div>
                    <ChevronRight size={18} />
                  </button>
                ))}
            </div>
            {!catalog.some((s) =>
              (s.title + ' ' + s.composer)
                .toLowerCase()
                .includes(query.toLowerCase()),
            ) && (
              <p className="empty-library">
                Партии по этому запросу не найдены.
              </p>
            )}
          </section>
        )}
        <footer>
          <span>
            <AudioLines size={16} />
            vocaltrainer <i /> Вокальная студия
          </span>
          <span>
            <ShieldCheck size={14} />
            Голос обрабатывается на устройстве
          </span>
        </footer>
      </main>
      {dialog === 'import' && (
        <ImportDialog close={() => setDialog('')} onImported={imported} />
      )}
      {dialog === 'help' && <HelpDialog close={() => setDialog('')} />}
      {dialog === 'settings' && score && (
        <Dialog title="Параметры репетиции" close={() => setDialog('')}>
          <div className="settings-fields">
            <label>
              Партия
              <select
                aria-label="Партия"
                value={part}
                onChange={(e) => configure({ partIndex: +e.target.value })}
              >
                {parts.map((p, i) => (
                  <option key={i} value={i}>
                    {p.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Скорость
              <select
                aria-label="Скорость"
                value={speed}
                onChange={(e) => configure({ rate: +e.target.value })}
              >
                {[0.5, 0.65, 0.75, 0.85, 1, 1.15, 1.25, 1.5].map((r) => (
                  <option key={r} value={r}>
                    {r.toLocaleString('ru')}× · {Math.round(score.bpm * r)} BPM
                  </option>
                ))}
              </select>
            </label>
            <label>
              Транспонирование
              <select
                aria-label="Транспонирование"
                value={shift}
                onChange={(e) => configure({ trans: +e.target.value })}
              >
                {Array.from({ length: 25 }, (_, i) => i - 12).map((v) => (
                  <option value={v} key={v}>
                    {v === 0
                      ? 'Исходная высота'
                      : (v > 0 ? '+' : '') + v + ' полут.'}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <button className="primary wide" onClick={() => setDialog('')}>
            Готово
          </button>
        </Dialog>
      )}
      {notice && (
        <div role="status" className="toast">
          <Check size={16} />
          {notice}
          <button
            aria-label="Закрыть уведомление"
            onClick={() => setNotice('')}
          >
            <X size={15} />
          </button>
        </div>
      )}
    </>
  );
}
createRoot(document.getElementById('root')).render(<App />);
