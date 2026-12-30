import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, App, Button, Empty, Progress, Select, Spin, Tooltip } from 'antd';
import {
  InfoCircleOutlined,
  ReloadOutlined,
  FolderOpenOutlined,
  SafetyOutlined,
  RightOutlined,
} from '@ant-design/icons';
import { useLocation, useNavigate } from 'react-router';
import { useSpaceStore } from '@/stores/spaceStore';
import { useBrowseStore } from '@/stores/browseStore';
import { useStorageJob } from './useStorageJob';
import { analyze, folderView, type IndexedEntry } from './analysis';
import { CapacityStrip, FolderDistribution, DailyHistory } from './StorageCharts';
import { CleanupBar, Duplicates } from './Duplicates';
import { StorageFiles, StoragePreview, StorageRow } from './StorageFiles';
import type { Report } from './model';
import '@/features/browse/components/Home/recentFilesHome.css';
import './storagePage.css';

const tabs = ['folders', 'duplicate', 'large', 'old', 'history'];
type JobState = ReturnType<typeof useStorageJob>;
interface Position {
  at: string;
  id: number;
  tab: string;
  prefix: string;
  preview?: number;
  version?: string;
}
const positions = new Map<string, { top: number; limit: number }>();

export default function Storage() {
  const state = useStorageJob();
  const { job, result, scope, busy, run, error, pollError } = state;
  const { t } = useTranslation();
  const { message } = App.useApp();
  const navigate = useNavigate();
  const spaces = useSpaceStore((s) => s.spaces);
  const [detail, setDetail] = useState(false);
  useEffect(() => {
    if (!result) return;
    const [summary, ...items] = result.split('\n');
    void message.open({
      key: 'storage-result',
      duration: items.some((item) => item.startsWith('×')) ? 0 : 6,
      content: (
        <details className="storage-result">
          <summary>{summary}</summary>
          {items.join('\n')}
          <br />
          <Button type="text" onClick={() => void navigate('/trash')}>
            {t('storage.trash')}
          </Button>
          <Button type="text" onClick={() => message.destroy('storage-result')}>
            {t('storage.dismiss')}
          </Button>
        </details>
      ),
    });
    return () => message.destroy('storage-result');
  }, [result, message, t, navigate]);
  const running = job?.state === 'running';
  const empty = job && !running && !job.report;
  return (
    <div className="storage-page">
      {pollError && <Alert type="warning" title={t('storage.reconnecting')} />}
      {error && <Alert type="error" title={t('storage.' + error)} />}
      {job?.report ? (
        <Dashboard key={scope + job.report.at} report={job.report} state={state} />
      ) : (
        <div className="storage-scroll">
          <div className="storage-inner">
            <header className="recent-home-header">
              <h1>{t('storage.title')}</h1>
            </header>
            {!job && !error && scope && <Spin />}
            {!scope && <Empty description={t('storage.readOnly')} />}
            {running && (
              <div className="storage-start" role="status">
                <Spin />
                <h2>{t('storage.running')}</h2>
                {job.total > 0 && (
                  <Progress showInfo={false} percent={Math.min(99, (100 * job.done) / job.total)} />
                )}
                <span>
                  {job.done.toLocaleString()} / {job.total.toLocaleString()}
                </span>
                <Button loading={busy} onClick={() => void run('DELETE')}>
                  {t('storage.stop')}
                </Button>
              </div>
            )}
            {(empty || (!job && error)) && (
              <div className="storage-start">
                <Empty
                  image={Empty.PRESENTED_IMAGE_SIMPLE}
                  description={
                    job && job.state !== 'idle'
                      ? t('storage.' + job.state)
                      : spaces
                          .filter((s) => !s.source_kind)
                          .map((s) => s.space_name)
                          .join(' · ') || t('storage.empty')
                  }
                />
                <div>
                  <Button type="primary" loading={busy} onClick={() => void run('POST')}>
                    {t('storage.start')}
                  </Button>
                  <Tooltip
                    title={t('storage.idle')}
                    open={detail}
                    onOpenChange={setDetail}
                    trigger={['hover', 'focus', 'click']}
                  >
                    <Button type="text" aria-label={t('storage.idle')} icon={<InfoCircleOutlined />} />
                  </Tooltip>
                </div>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

function Dashboard({ report, state }: { report: Report; state: JobState }) {
  const { t, i18n } = useTranslation();
  const location = useLocation();
  const navigate = useNavigate();
  const spaces = useSpaceStore((s) => s.spaces);
  const { busy, job, run } = state;
  const current: Position | undefined = location.state?.storage;
  const position =
    current?.at === report.at ? current : { at: report.at, id: 0, tab: 'folders', prefix: '' };
  const { id, tab, prefix } = position;
  const viewport = useRef<HTMLDivElement>(null);
  const [limit, setLimit] = useState(() => positions.get(location.key)?.limit ?? 50);
  const [selected, setSelected] = useState<number[]>([]);
  const [overrides, setOverrides] = useState(new Map<number, number>());
  const data = useMemo(() => analyze(report, id), [report, id]);
  const folders = useMemo(() => folderView(data.files, id, prefix, data.spaces), [data, id, prefix]);
  const keeperIndex = (group: number) => overrides.get(group) ?? data.keepers.get(group);
  const keepers = new Map<number, number>();
  for (const i of selected) {
    const group = report.files[i]?.group;
    if (group) {
      const index = keeperIndex(group);
      if (index !== undefined) keepers.set(group, index);
    }
  }
  const rows =
    tab === 'show' ? folders.show : tab === 'direct' ? folders.direct : (data.categories[tab] ?? []);
  const preview =
    position.version === job?.id && position.preview !== undefined
      ? report.files[position.preview]
      : undefined;
  const access = useMemo(() => new Map(spaces.map((s) => [s.id, s])), [spaces]);
  const name = (n: number) =>
    access.get(n)?.space_name ?? report.spaces.find((s) => s.id === n)?.usage.spaceName ?? '';
  const canWrite = (f: IndexedEntry) =>
    (!id || id === f.spaceId) && !!access.get(f.spaceId)?.can_write_files;
  const retained = (f: IndexedEntry) => (f.group ? keeperIndex(f.group) === f.i : !!f.keep);
  const locationKey = location.key;
  const opener = useRef<HTMLElement | null>(null);
  const selectionScope = JSON.stringify([id, tab, prefix, job?.id]);
  const [selectionKey, setSelectionKey] = useState(selectionScope);
  if (selectionKey !== selectionScope) {
    setSelectionKey(selectionScope);
    setLimit(positions.get(locationKey)?.limit ?? 50);
    setSelected([]);
    setOverrides(new Map());
  }
  useEffect(() => {
    if (preview) return;
    const el = viewport.current;
    const saved = positions.get(locationKey);
    if (!el) return;
    // Large folders render their rows after a worker returns the sorted indices.
    const restore = () => {
      if (el.querySelector('.storage-files-sort[aria-busy]')) return;
      observer.disconnect();
      el.scrollTop = saved?.top ?? 0;
      opener.current?.focus({ preventScroll: true });
      opener.current = null;
    };
    const observer = new MutationObserver(restore);
    observer.observe(el, { childList: true, subtree: true });
    const frame = requestAnimationFrame(restore);
    return () => {
      observer.disconnect();
      cancelAnimationFrame(frame);
    };
  }, [locationKey, preview]);
  function remember() {
    if (positions.size >= 50) positions.delete(positions.keys().next().value!);
    positions.set(locationKey, { top: viewport.current?.scrollTop ?? 0, limit });
  }
  function visit(next: Position) {
    remember();
    void navigate('/storage', { state: { storage: next } });
  }
  function change(next: string, space = id, path = '') {
    visit({ at: report.at, id: space, tab: next, prefix: path });
  }
  function open(n: number, path: string) {
    const space = access.get(n);
    if (space) {
      remember();
      useBrowseStore.getState().setPath(path, space);
      void navigate('/');
    }
  }
  const row = (file: IndexedEntry) => {
    const keeper = retained(file);
    const checked = selected.includes(file.i);
    const writable = canWrite(file);
    const changeKeeper = () => {
      if (!file.group || busy) return;
      setOverrides((prev) => new Map(prev).set(file.group!, file.i));
      setSelected((prev) => prev.filter((i) => report.files[i]?.group !== file.group));
    };
    return (
      <StorageRow
        key={file.i}
        file={file}
        spaceName={name(file.spaceId)}
        selected={checked}
        disabled={busy || keeper || !writable || (!checked && selected.length >= 100)}
        keeper={keeper}
        readOnly={!writable}
        onSelect={() =>
          setSelected((prev) => (checked ? prev.filter((i) => i !== file.i) : [...prev, file.i]))
        }
        onPreview={() => {
          opener.current = document.activeElement as HTMLElement;
          visit({ ...position, preview: file.i, version: job?.id });
        }}
        onLocate={() => open(file.spaceId, file.path.slice(0, file.path.lastIndexOf('/') + 1))}
        action={
          tab === 'duplicate' && file.group && !keeper && writable ? (
            <Tooltip title={t('storage.setKeeper')}>
              <Button
                className="storage-keep-choice"
                size="small"
                disabled={busy}
                icon={<SafetyOutlined />}
                aria-label={t('storage.setKeeper') + ' ' + file.path}
                onClick={changeKeeper}
              >
                {t('storage.setKeeper')}
              </Button>
            </Tooltip>
          ) : undefined
        }
      />
    );
  };
  async function move() {
    const groups = new Set(selected.map((i) => report.files[i].group));
    const changed = [...overrides]
      .filter(([group, index]) => groups.has(group) && data.keepers.get(group) !== index)
      .map(([, i]) => i);
    await run('POST', selected, changed);
    setSelected([]);
    setOverrides(new Map());
  }
  const more = () => setLimit((n) => n + 50);
  const folderTab = ['folders', 'direct', 'show'].includes(tab);
  const time = new Date(report.at);
  const selectedTab = folderTab ? 'folders' : tab;
  return (
    <>
      <div ref={viewport} className="storage-scroll" hidden={!!preview}>
        <div className="storage-inner">
          <header className="recent-home-header">
            <h1>{t('storage.title')}</h1>
            <div className="recent-home-controls">
              <Select
                aria-label={t('storage.all')}
                value={id}
                options={[
                  { value: 0, label: t('storage.all') },
                  ...report.spaces.map((s) => ({ value: s.id, label: s.usage.spaceName })),
                ]}
                onChange={(n: number) => change('folders', n)}
              />
              <Tooltip title={time.toLocaleString(i18n.language)}>
                <time dateTime={report.at}>
                  {time.toLocaleTimeString(i18n.language, { hour: '2-digit', minute: '2-digit' })}
                </time>
              </Tooltip>
              <Tooltip title={t('storage.again')}>
                <Button
                  type="text"
                  loading={busy}
                  icon={<ReloadOutlined />}
                  aria-label={t('storage.again')}
                  onClick={() => void run('POST')}
                />
              </Tooltip>
            </div>
          </header>
          {!!report.unavailable?.length && (
            <Alert
              type="warning"
              title={t('storage.unavailable') + ' · ' + report.unavailable.map(name).join(', ')}
            />
          )}
          {!!report.skipped && (
            <Alert type="warning" title={t('storage.skipped') + ' ' + report.skipped} />
          )}
          <CapacityStrip
            used={data.used}
            types={data.types}
            trash={data.trash}
            quota={data.quota}
            onType={(key) => change(key)}
            canTrash={data.spaces.some((s) => access.get(s.id)?.can_write_files)}
          />
          <nav className="recent-home-tabs storage-tabs" aria-label={t('storage.title')}>
            {tabs.map((k) => (
              <button
                key={k}
                aria-label={t('storage.' + k)}
                aria-pressed={selectedTab === k}
                onClick={() => change(k)}
              >
                <span>{t('storage.' + k)}</span>
                <span className="storage-compact">{t('storage.short.' + k)}</span>
                {data.categories[k] && <small>{data.categories[k].length.toLocaleString()}</small>}
              </button>
            ))}
          </nav>
          {folderTab && !!id && (
            <div className="si-crumb">
              <button onClick={() => change('folders', 0)}>{t('storage.all')}</button>
              {[name(id), ...prefix.split('/').filter(Boolean)].map((part, i, parts) => (
                <span key={i}>
                  <RightOutlined />
                  <button
                    onClick={() => change('folders', id, i ? parts.slice(1, i + 1).join('/') + '/' : '')}
                  >
                    {part}
                  </button>
                </span>
              ))}
              <Tooltip title={t('storage.open')}>
                <Button
                  type="text"
                  icon={<FolderOpenOutlined />}
                  aria-label={t('storage.open')}
                  onClick={() => open(id, prefix.replace(/\/$/, ''))}
                />
              </Tooltip>
            </div>
          )}
          {tab === 'folders' ? (
            <FolderDistribution
              key={id + prefix}
              tiles={folders.tiles}
              label={(n) => (id ? n || t('storage.here') : name(+n))}
              drill={(n) =>
                id ? change(n ? 'folders' : 'direct', id, prefix + n) : change('folders', +n)
              }
              onFiles={() => change('show', id, prefix)}
            />
          ) : tab === 'history' ? (
            <DailyHistory spaces={data.spaces} />
          ) : tab === 'duplicate' ? (
            <Duplicates
              key={id}
              rows={rows}
              limit={limit}
              onMore={more}
              row={row}
              canSuggest={(f) => canWrite(f) && !f.protected && !retained(f)}
              onSuggest={setSelected}
              selected={selected}
            />
          ) : (
            <>
              {!tabs.includes(tab) && <h2>{t('storage.' + tab)}</h2>}
              <StorageFiles
                rows={rows}
                row={row}
                limit={limit}
                onMore={more}
                onSort={() => setSelected([])}
              />
            </>
          )}
          {selected.length > 0 && (
            <CleanupBar
              key={job?.id}
              files={report.files}
              selected={selected}
              keepers={keepers}
              name={name}
              clear={() => setSelected([])}
              move={move}
              busy={busy}
            />
          )}
        </div>
      </div>
      {preview && <StoragePreview file={preview} onClose={() => void navigate(-1)} />}
    </>
  );
}
