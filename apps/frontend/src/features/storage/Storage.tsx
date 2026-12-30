import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Modal, Select, Spin, Alert } from 'antd';
import { Link, useNavigate } from 'react-router';
import { apiFetch } from '@/api/client';
import { useSpaceStore } from '@/stores/spaceStore';
import { useBrowseStore } from '@/stores/browseStore';
import { formatSize } from '@/features/browse/constants';
import { folders, kind, layout, sizeOf, type Entry, type Job, type Report } from './model';
import './storage.css';

const endpoint = '/api/library/storage';
const size = (bytes: number) => formatSize(bytes).replace(/([KMGT])B$/, '$1iB');
export default function Storage() {
  const { t } = useTranslation();
  const [job, setJob] = useState<Job>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState('');
  const spaces = useSpaceStore((s) => s.spaces);
  const scopeKey = spaces.map((s) => [s.id, s.can_write_files].join(':')).join(',');
  const [pollError, setPollError] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    async function poll() {
      try {
        const response = await apiFetch(endpoint, { signal: controller.signal });
        if (response.status === 403) {
          setJob(undefined);
          setResult('');
          setError('retry');
          return;
        }
        if (!response.ok) throw Error();
        const value: Job = await response.json();
        if (controller.signal.aborted) return;
        setPollError(false);
        setJob(value);
        if (value.state === 'running') timer = window.setTimeout(poll, 1200);
      } catch {
        if (!controller.signal.aborted) {
          setPollError(true);
          timer = window.setTimeout(poll, 4000);
        }
      }
    }
    if (!busy) void poll();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [busy, spaces]);
  async function run(method: string, items?: number[]) {
    setBusy(true);
    setError('');
    setResult('');
    try {
      const response = await apiFetch(endpoint + (items ? '/trash' : ''), {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: items ? JSON.stringify({ id: job?.id, items }) : undefined,
      });
      if (!response.ok) {
        if (response.status === 403) setJob(undefined);
        setError(response.status === 409 && !items ? 'busy' : 'retry');
        return;
      }
      if (items && job?.report) {
        const data: { moved: number[]; skipped: number[] } = await response.json();
        const files = job.report.files;
        if (data.moved.length) useBrowseStore.getState().invalidateTree();
        setResult(
          [
            t('storage.moved') +
              ' ' +
              data.moved.length +
              ' · ' +
              t('storage.skipped') +
              ' ' +
              data.skipped.length,
            ...[...data.skipped, ...data.moved].map(
              (i) =>
                (data.skipped.includes(i) ? '× ' : '✓ ') +
                spaces.find((s) => s.id === files[i].spaceId)?.space_name +
                ' / ' +
                files[i].path,
            ),
          ].join('\n'),
        );
        setJob(undefined);
      } else setJob(await response.json());
    } catch {
      setError('retry');
    } finally {
      setBusy(false);
    }
  }
  const running = job?.state === 'running';
  return (
    <div className="si-scroll">
      <section className="si">
        {pollError && <Alert type="warning" title={t('storage.reconnecting')} />}
        <header className={job?.state === 'idle' ? 'si-panel si-idle' : ''}>
          <h1>{t('storage.title')}</h1>
          {job?.state === 'idle' && (
            <div>
              <p>{t('storage.idle')}</p>
              {spaces
                .filter((s) => !s.source_kind)
                .map((s) => s.space_name)
                .join(' · ')}
            </div>
          )}
          <Button
            type={running ? 'default' : 'primary'}
            loading={busy}
            disabled={!job && !error}
            onClick={() => void run(running ? 'DELETE' : 'POST')}
          >
            {t(running ? 'storage.stop' : job?.report ? 'storage.again' : 'storage.start')}
          </Button>
        </header>
        {error && <Alert type="error" title={t('storage.' + error)} />}
        {result && (
          <div className="si-panel si-result">
            {result}
            <br />
            <Link to="/trash">{t('storage.trash')}</Link>
          </div>
        )}
        {running && (
          <div className="si-panel">
            <Spin /> {t('storage.running')} · {job.done.toLocaleString()} / {job.total.toLocaleString()}
          </div>
        )}
        {job && job.state !== 'idle' && !running && !job.report && (
          <div className="si-panel">{t('storage.' + job.state)}</div>
        )}
        {job?.report && (
          <Dashboard
            key={job.id + scopeKey}
            report={job.report}
            busy={busy}
            move={(items) => run('POST', items)}
          />
        )}
      </section>
    </div>
  );
}

function Dashboard({
  report,
  busy,
  move,
}: {
  report: Report;
  busy: boolean;
  move: (items: number[]) => Promise<void>;
}) {
  const { t, i18n } = useTranslation();
  const spaces = useSpaceStore((s) => s.spaces);
  const navigate = useNavigate();
  const [id, setId] = useState(0);
  const [prefix, setPrefix] = useState('');
  const [tab, setTab] = useState('folders');
  const [limit, setLimit] = useState(50);
  const [selected, setSelected] = useState<number[]>([]);
  const [confirm, setConfirm] = useState(false);
  const scope = report.spaces.filter((s) => !id || s.id === id);
  const files = useMemo(
    () => report.files.map((f, i) => ({ ...f, i })).filter((f) => !id || id === f.spaceId),
    [report, id],
  );
  const total = scope.reduce((n, s) => n + s.usage.usedBytes, 0);
  const trash = scope.reduce((n, s) => n + s.usage.trashBytes, 0);
  const quota = scope[0]?.usage.quotaBytes;
  const writable = (f: Entry) =>
    (!id || id === f.spaceId) && spaces.some((s) => s.id === f.spaceId && s.can_write_files);
  const keepers = useMemo(
    () => new Map(report.files.filter((f) => f.group && f.keep).map((f) => [f.group, f])),
    [report],
  );
  const name = (spaceId: number) => spaces.find((s) => s.id === spaceId)?.space_name;
  function open(spaceId: number, path: string) {
    const sp = spaces.find((s) => s.id === spaceId);
    if (sp) {
      useBrowseStore.getState().setPath(path, sp);
      navigate('/');
    }
  }
  function change(next: string, space = id, path = '') {
    setSelected([]);
    setLimit(50);
    setTab(next);
    setId(space);
    setPrefix(path);
  }
  const { duplicates, categories, types, tiles } = useMemo(() => {
    const cutoff = new Date(report.at);
    cutoff.setFullYear(cutoff.getFullYear() - 1);
    const groups = new Set(files.filter((f) => f.group).map((f) => f.group));
    const duplicates = report.files
      .flatMap((f, i) => (f.group && groups.has(f.group) ? [{ ...f, i }] : []))
      .sort((a, b) => a.group! - b.group!);
    const categories: Record<string, typeof files> = {
      duplicate: duplicates,
      large: files.filter((f) => f.size >= 2 ** 30),
      old: files.filter((f) => new Date(f.modified) <= cutoff),
      show: files.filter((f) => f.path.startsWith(prefix)),
      direct: files.filter((f) => f.path.slice(0, f.path.lastIndexOf('/') + 1) === prefix),
    };
    const types = ['video', 'photos', 'audio', 'docs', 'other'];
    for (const type of types) categories[type] = [];
    const totals = new Map<number, { bytes: number; count: number }>();
    for (const file of files) {
      categories[kind(file)].push(file);
      const sum = totals.get(file.spaceId) ?? { count: 0, bytes: 0 };
      sum.count++;
      sum.bytes += file.size;
      totals.set(file.spaceId, sum);
    }
    const tiles = id
      ? folders(categories.show, prefix)
      : report.spaces
          .map((s) => ({
            name: String(s.id),
            bytes: totals.get(s.id)?.bytes ?? 0,
            count: totals.get(s.id)?.count ?? 0,
          }))
          .sort((a, b) => b.bytes - a.bytes);
    return { duplicates, categories, types, tiles };
  }, [files, id, prefix, report]);
  const rows = categories[tab] ?? [];
  const suggestions = rows
    .slice(0, limit)
    .filter((f) => !f.protected && !f.keep && writable(f))
    .slice(0, 100)
    .map((f) => f.i);
  const tileBytes = tiles.reduce((n, v) => n + v.bytes, 0);
  const share = (bytes: number) => Math.round((100 * bytes) / (tileBytes || 1)) + '%';
  const label = (n: string) => (id ? n || t('storage.here') : name(+n));
  const drill = (n: string) =>
    id ? change(n ? 'folders' : 'direct', id, prefix + n) : change('folders', +n);
  const history = new Map<string, number>();
  const samples = new Map<string, number>();
  for (const sp of scope)
    for (const h of sp.history) {
      history.set(h.day, (history.get(h.day) ?? 0) + h.bytes);
      samples.set(h.day, (samples.get(h.day) ?? 0) + 1);
    }
  const days = [...history].sort(([a], [b]) => b.localeCompare(a)).slice(0, 90);
  const max = Math.max(1, ...history.values());
  const selectedSize = sizeOf(selected.map((i) => report.files[i]));
  return (
    <>
      <header>
        <Select
          aria-label={t('storage.all')}
          value={id}
          options={[
            { value: 0, label: t('storage.all') },
            ...report.spaces.map((s) => ({ value: s.id, label: s.usage.spaceName })),
          ]}
          onChange={(v: number) => change('folders', v)}
        />
        <small>
          {new Date(report.at).toLocaleString(i18n.language)} · {t('storage.skipped')} {report.skipped}
        </small>
      </header>
      <div className="si-stats">
        <button onClick={() => change('folders')}>
          {t('storage.usage')}
          <strong>
            {size(total)}
            {id && quota ? ' / ' + size(quota) : ''}
          </strong>
        </button>
        <button onClick={() => change('show')}>
          {t('storage.indexed')} · {files.length.toLocaleString()}
          <strong>{size(sizeOf(files))}</strong>
        </button>
        <button onClick={() => change('duplicate')}>
          {t('storage.estimate')}
          <strong>{size(sizeOf(duplicates.filter((f) => !f.keep && (!id || f.spaceId === id))))}</strong>
        </button>
        {scope.some((s) => spaces.some((sp) => sp.id === s.id && sp.can_write_files)) ? (
          <Link to="/trash">
            {t('storage.trash')}
            <strong>{size(trash)}</strong>
          </Link>
        ) : (
          <div>
            {t('storage.trash')}
            <strong>{size(trash)}</strong>
          </div>
        )}
      </div>
      <small>{t('storage.note')}</small>
      {!!report.unavailable?.length && (
        <Alert
          type="warning"
          title={t('storage.unavailable') + ' · ' + report.unavailable.map(name).join(', ')}
        />
      )}
      <nav>
        {['folders', 'duplicate', 'large', 'old', 'history'].map((k) => (
          <button key={k} aria-pressed={tab === k} onClick={() => change(k)}>
            {t('storage.' + k)} {categories[k]?.length}
          </button>
        ))}
      </nav>
      {id !== 0 && tab !== 'duplicate' && (
        <header>
          <div className="si-crumb">
            <Button size="small" onClick={() => change('folders', 0)}>
              {t('storage.all')}
            </Button>
            <Button size="small" onClick={() => change('folders', id)}>
              {name(id)}
            </Button>
            {prefix
              .split('/')
              .filter(Boolean)
              .map((part, i, parts) => (
                <Button
                  size="small"
                  key={i}
                  onClick={() => change('folders', id, parts.slice(0, i + 1).join('/') + '/')}
                >
                  {part}
                </Button>
              ))}
          </div>
          <Button onClick={() => open(id, prefix.replace(/\/$/, ''))}>{t('storage.open')}</Button>
        </header>
      )}
      {tab === 'folders' ? (
        <div className="si-grid">
          <div className="si-panel">
            <header>
              <h2>{t('storage.folders')}</h2>
              <Button onClick={() => change('show', id, prefix)}>{t('storage.show')}</Button>
            </header>
            {tiles.some((v) => v.bytes > 0) && (
              <>
                <small className="si-caption">{t('storage.top')}</small>
                <div className="si-map">
                  {layout(tiles.filter((v) => v.bytes).slice(0, 12)).map((v, i) => (
                    <button
                      key={v.name}
                      title={label(v.name) + ' · ' + size(v.bytes) + ' · ' + v.count}
                      style={{
                        left: v.x + '%',
                        top: v.y + '%',
                        width: v.w + '%',
                        height: v.h + '%',
                        backgroundColor: ['#20576c', '#287b78', '#366b95', '#566476'][i % 4],
                      }}
                      onClick={() => drill(v.name)}
                    >
                      <span>{label(v.name)}</span>
                      {size(v.bytes)} · {share(v.bytes)}
                    </button>
                  ))}
                </div>
              </>
            )}
            {tiles.slice(0, limit).map((v) => (
              <button className="si-line" key={v.name} onClick={() => drill(v.name)}>
                <span>
                  {label(v.name)} · {v.count}
                </span>
                <b>
                  {size(v.bytes)} · {share(v.bytes)} ›
                </b>
              </button>
            ))}
            {!tiles.length && t('storage.empty')}
          </div>
          <div className="si-panel">
            <h2>{t('storage.indexed')}</h2>
            {types.map((type) => (
              <button className="si-line" key={type} onClick={() => change(type)}>
                <span>
                  {t('storage.' + type)} · {categories[type].length}
                </span>
                <b>{size(sizeOf(categories[type]))}</b>
                <meter min={0} max={sizeOf(files) || 1} value={sizeOf(categories[type])} />
              </button>
            ))}
          </div>
        </div>
      ) : tab === 'history' ? (
        <div className="si-panel">
          <small>{t('storage.daily')}</small>
          {days.map(([date, bytes]) => (
            <div className="si-line" key={date}>
              {date}{' '}
              {scope.length > 1 && (
                <small>
                  {samples.get(date)} / {scope.length} {t('storage.spaces')}
                </small>
              )}
              <b>{size(bytes)}</b>
              <meter min={0} max={max} value={bytes} />
            </div>
          ))}
          {!days.length && t('storage.empty')}
        </div>
      ) : (
        <div className="si-panel">
          <header>
            <h2>
              {t('storage.' + tab)} · {rows.length.toLocaleString()}
            </h2>
            {tab === 'duplicate' && (
              <Button disabled={!suggestions.length} onClick={() => setSelected(suggestions)}>
                {t('storage.recommend')}
              </Button>
            )}
          </header>
          {tab === 'duplicate' && (
            <small>
              {id !== 0 && t('storage.outside') + ' '}
              {suggestions.length ? t('storage.suggestion') : t('storage.none')}
            </small>
          )}
          {rows.length > 0 && (
            <div className="si-actions">
              <span>
                {t('storage.selected')} {t('storage.count')} {selected.length} · {size(selectedSize)}
              </span>
              {selected.length > 0 && (
                <Button onClick={() => setSelected([])}>{t('storage.clear')}</Button>
              )}
              <Button disabled={!selected.length} danger onClick={() => setConfirm(true)}>
                {t('storage.move')}
              </Button>
            </div>
          )}
          {!rows.length && t('storage.empty')}
          {rows.slice(0, limit).map((f) => (
            <div className="si-file" key={f.i}>
              {f.keep || !writable(f) ? (
                <span className="si-lock" aria-hidden="true">
                  –
                </span>
              ) : (
                <input
                  type="checkbox"
                  aria-label={f.path}
                  checked={selected.includes(f.i)}
                  disabled={
                    f.keep || !writable(f) || (selected.length >= 100 && !selected.includes(f.i))
                  }
                  onChange={(e) =>
                    setSelected(
                      e.target.checked ? [...selected, f.i] : selected.filter((i) => i !== f.i),
                    )
                  }
                />
              )}
              <button
                onClick={() => open(f.spaceId, f.path.slice(0, f.path.lastIndexOf('/') + 1))}
                title={t('storage.open')}
              >
                {f.path}
                <small>
                  {name(f.spaceId)} · {new Date(f.modified).toLocaleDateString(i18n.language)}{' '}
                  {f.group && ' · ' + t('storage.group') + ' ' + f.group}{' '}
                  {f.keep ? (
                    <strong className="si-badge">{t('storage.keep')}</strong>
                  ) : !writable(f) ? (
                    t('storage.readOnly')
                  ) : f.protected ? (
                    t('storage.protected')
                  ) : (
                    ''
                  )}
                </small>
              </button>
              <b>{size(f.size)}</b>
            </div>
          ))}
          {rows.length > 0 && <small>{t('storage.limit')}</small>}
        </div>
      )}
      {(tab === 'folders' ? tiles.length : rows.length) > limit && (
        <Button onClick={() => setLimit(limit + 50)}>{t('storage.more')}</Button>
      )}
      <Modal
        title={t('storage.confirm')}
        open={confirm}
        okText={t('storage.move')}
        cancelText={t('storage.stop')}
        confirmLoading={busy}
        onCancel={() => setConfirm(false)}
        onOk={async () => {
          await move(selected);
          setConfirm(false);
        }}
      >
        <p>{t('storage.warning')}</p>
        <b>
          {t('storage.count')} {selected.length} · {size(selectedSize)}
        </b>
        <div className="si-result">
          {selected
            .map((i) => {
              const file = report.files[i];
              const keep = keepers.get(file.group);
              return (
                t('storage.move') +
                ' · ' +
                name(file.spaceId) +
                ' / ' +
                file.path +
                (keep ? '\n' + t('storage.keep') + ' · ' + name(keep.spaceId) + ' / ' + keep.path : '')
              );
            })
            .join('\n\n')}
        </div>
      </Modal>
    </>
  );
}
