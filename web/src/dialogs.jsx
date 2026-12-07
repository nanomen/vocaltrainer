import React, { useEffect, useRef, useState } from 'react';
import {
  X,
  Upload,
  FileMusic,
  ScanLine,
  LoaderCircle,
  Music2,
  Mic,
  Activity,
  Check,
} from 'lucide-react';

export function Dialog({ title, children, close }) {
  const ref = useRef(null),
    onClose = useRef(close);
  onClose.current = close;
  useEffect(() => {
    const el = ref.current;
    const previous = document.activeElement;
    el.showModal();
    document.body.style.overflow = 'hidden';
    return () => {
      el.close();
      document.body.style.overflow = '';
      previous?.focus?.();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className="dialog"
      onCancel={(e) => {
        e.preventDefault();
        onClose.current();
      }}
      onClick={(e) => {
        if (e.target === ref.current) {
          const b = e.currentTarget.getBoundingClientRect();
          if (
            e.clientX < b.left ||
            e.clientX > b.right ||
            e.clientY < b.top ||
            e.clientY > b.bottom
          )
            onClose.current();
        }
      }}
      aria-labelledby="dialog-title"
    >
      <div className="dialog-head">
        <h2 id="dialog-title">{title}</h2>
        <button className="icon-btn" aria-label="Закрыть" onClick={close}>
          <X size={20} />
        </button>
      </div>
      {children}
    </dialog>
  );
}
export function ImportDialog({ close, onImported }) {
  const [kind, setKind] = useState('midi'),
    [busy, setBusy] = useState(false),
    [queued, setQueued] = useState(false),
    [err, error] = useState(''),
    [fileName, setFileName] = useState(''),
    [drag, setDrag] = useState(false);
  const input = useRef(),
    controller = useRef();
  useEffect(() => () => controller.current?.abort(), []);
  async function load(file) {
    if (!file || busy) return;
    error('');
    const suffix = file.name.toLowerCase().split('.').pop();
    if (!['midi', 'mid', 'png', 'jpg', 'jpeg', 'pdf'].includes(suffix)) {
      error('Выберите MIDI, PDF, JPG или PNG.');
      return;
    }
    if (file.size > 12 * 1024 * 1024) {
      error('Файл слишком большой. Максимальный размер — 12 МБ.');
      return;
    }
    const type = ['mid', 'midi'].includes(suffix) ? 'midi' : 'sheet';
    setKind(type);
    setFileName(file.name);
    setBusy(true);
    setQueued(false);
    const form = new FormData();
    form.append('file', file);
    controller.current = new AbortController();
    try {
      const signal = controller.current.signal;
      let response = await fetch(type === 'sheet' ? '/api/scores?async=1' : '/api/scores', {
        method: 'POST', body: form, signal,
      });
      let data = await response.json().catch(() => ({}));
      if (response.status === 202) {
        const { status_url, id, title } = data;
        do {
          setQueued(data.status !== 'processing');
          await new Promise(resolve => setTimeout(resolve, 2000));
          signal.throwIfAborted();
          response = await fetch(status_url, { signal, cache: 'no-store' });
          data = await response.json().catch(() => ({}));
        } while (response.status === 202);
        data.id = id;
        data.title = title;
      }
      if (!response.ok || !data.parts)
        throw new Error(data.error || 'Не удалось загрузить партитуру. Повторите попытку.');
      await onImported(data, signal);
    } catch (e) {
      if (e.name !== 'AbortError') {
        error(e.message);
        setBusy(false);
      }
    }
  }
  return (
    <Dialog title="Загрузить ноты" close={close}>
      <p className="dialog-lead">Добавьте партитуру в свою библиотеку.</p>
      <div className="import-tabs">
        {[
          ['midi', FileMusic, 'MIDI-файл'],
          ['sheet', ScanLine, 'PDF или фото'],
        ].map(([v, I, t]) => (
          <button
            key={v}
            className={kind === v ? 'selected' : ''}
            disabled={busy}
            onClick={() => {
              setKind(v);
              error('');
            }}
          >
            <I size={17} />
            {t}
          </button>
        ))}
      </div>
      <input
        hidden
        ref={input}
        type="file"
        accept={kind === 'midi' ? '.mid,.midi' : '.pdf,.jpg,.jpeg,.png'}
        onChange={(e) => {
          load(e.target.files[0]);
          e.target.value = '';
        }}
      />
      <button
        className={'dropzone' + (drag ? ' dragging' : '')}
        onDragOver={(e) => {
          e.preventDefault();
          setDrag(true);
        }}
        onDragLeave={() => setDrag(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDrag(false);
          load(e.dataTransfer.files[0]);
        }}
        disabled={busy}
        onClick={() => input.current.click()}
      >
        <span className="drop-icon">
          {busy ? <LoaderCircle className="spin" /> : <Upload />}
        </span>
        <strong>
          {busy
            ? kind === 'midi'
              ? 'Читаем MIDI…'
              : queued ? 'В очереди на распознавание…' : 'Распознаём печатные ноты…'
            : 'Выберите или перетащите файл'}
        </strong>
        <span>
          {busy
            ? fileName
            : (kind === 'midi' ? 'MID, MIDI' : 'PDF, JPG, PNG') + ' · до 12 МБ'}
        </span>
      </button>
      <p className="import-note">
        {kind === 'sheet'
          ? 'Лучше всего подойдёт чёткий скан или ровное фото печатных нот. Распознавание может занять несколько минут. Проверьте мелодию на слух перед репетицией.'
          : 'Если в MIDI несколько дорожек, вы сможете выбрать свою партию перед репетицией.'}
      </p>
      {err && (
        <p role="alert" className="error-box">
          {err}
        </p>
      )}
    </Dialog>
  );
}
export function HelpDialog({ close }) {
  return (
    <Dialog title="Как заниматься" close={close}>
      <div className="steps">
        {[
          [
            Music2,
            'Выберите партию',
            'Начните с демомелодии или загрузите свой MIDI, PDF или фото печатных нот. Для многодорожечного файла выберите голос в параметрах.',
          ],
          [
            Mic,
            'Включите микрофон',
            'Наденьте наушники и разрешите браузеру доступ к микрофону. Голос обрабатывается на вашем устройстве.',
          ],
          [
            Activity,
            'Пойте вместе с мелодией',
            'Нажмите «Начать». Оранжевые ноты показывают партию, зелёная линия — ваш голос. Если линия ниже ноты, пойте чуть выше.',
          ],
          [
            Check,
            'Проверьте точность',
            'Тюнер показывает отклонение в центах. В полутоне 100 центов. Здесь попаданием считается отклонение до 25 центов в любую сторону.',
          ],
        ].map(([I, t, desc]) => (
          <div className="step" key={t}>
            <span className="tile">
              <I size={19} />
            </span>
            <div>
              <h3>{t}</h3>
              <p>{desc}</p>
            </div>
          </div>
        ))}
      </div>
      <button className="primary wide" onClick={close}>
        К практике
      </button>
    </Dialog>
  );
}
