import { useEffect, useRef, useState } from 'react';
import { IndexDialog, type IndexTarget } from '@/features/space/IndexDialog';
import { Button, Typography, Select, App } from 'antd';
import { useTranslation } from 'react-i18next';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingRow from '../components/SettingRow';
import { FolderOutlined } from '@ant-design/icons';
import SettingsDetail from '../components/SettingsDetail';
import SettingGroup from '../components/SettingGroup';

import ProcessingDiagnostics, { type Diagnostic } from './ProcessingDiagnostics';

export interface ProcessingSpace {
  diagnostics?: Diagnostic;
  spaceId: number;
  spaceName: string;
  pending: number;
  running: number;
  failed: number;
  retryable: number;
  paused?: boolean;
  scanning: boolean;
  offline: boolean;
}

interface Summary { slots?: number; ffmpegAvailable: boolean; spaces: ProcessingSpace[] }
interface FailurePage {
  items: { path: string; reason: string; state: 'failed' | 'queued' | 'running' }[];
  nextCursor: string;
}

function useProcessingResource<T>(url: string, revision: number) {
  const [resource, setResource] = useState<{ url: string; data?: T; error?: boolean }>();
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    let loading = false;
    const read = async () => {
      if (controller.signal.aborted || document.hidden || loading) return;
      loading = true;
      try {
        const response = await apiFetch(url, { signal: controller.signal, cache: 'no-store' });
        if (!response.ok) throw new Error('Processing request failed');
        const data: T = await response.json();
        if (!controller.signal.aborted) setResource({ url, data });
      } catch {
        if (!controller.signal.aborted) setResource({ url, error: true });
      } finally {
        loading = false;
        if (!controller.signal.aborted && !document.hidden) timer = window.setTimeout(read, 5000);
      }
    };
    const wake = () => {
      window.clearTimeout(timer);
      void read();
    };
    document.addEventListener('visibilitychange', wake);
    window.addEventListener('focus', wake);
    void read();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', wake);
      window.removeEventListener('focus', wake);
    };
  }, [url, revision]);
  return resource?.url === url ? resource : undefined;
}

function SpaceFailures({ space, revision, refresh }: {
  space: ProcessingSpace; revision: number; refresh: () => void;
}) {
  const { t } = useTranslation();
  const [cursors, setCursors] = useState(['']);
  const cursor = cursors[cursors.length - 1];
  const endpoint = `/api/library/processing/${space.spaceId}/failures?limit=50${cursor ? '&cursor=' + encodeURIComponent(cursor) : ''}`;
  const resource = useProcessingResource<FailurePage>(endpoint, revision);
  const page = resource?.data;
  const [retry, setRetry] = useState<'idle' | 'sending' | 'accepted' | 'error'>('idle');
  const retryController = useRef<AbortController | null>(null);
  useEffect(() => () => retryController.current?.abort(), []);
  useEffect(() => {
    if (retry !== 'accepted' && retry !== 'error') return;
    const timer = window.setTimeout(() => setRetry('idle'), 4000);
    return () => window.clearTimeout(timer);
  }, [retry]);
  // A live queue may shrink while an administrator is looking at a later page.
  useEffect(() => {
    if (cursor && page && !page.items.length && !page.nextCursor) {
      setCursors(current => current.at(-1) === cursor ? current.slice(0, -1) : current);
    }
  }, [cursor, page]);
  const retryFailed = async () => {
    if (retryController.current || !space.retryable) return;
    const controller = new AbortController();
    retryController.current = controller;
    setRetry('sending');
    try {
      const response = await apiFetch(`/api/spaces/${space.spaceId}/jobs/retry`, { method: 'POST', signal: controller.signal });
      if (!controller.signal.aborted) {
        setRetry(response.ok ? 'accepted' : 'error');
        refresh();
      }
    } catch {
      if (!controller.signal.aborted) setRetry('error');
    } finally {
      retryController.current = null;
    }
  };
  return <div className="processing-failures">
    {resource?.error && <p role="alert">{t('processing.loadError')} <Button size="small" onClick={refresh}>{t('processing.reload')}</Button></p>}
    {!resource && <p role="status">{t('processing.loading')}</p>}
    {page && <>
      <ul>{page.items.map(item => <li key={item.path}>
        <bdi>{item.path}</bdi>
        <span>{t(`fileOperations.thumbnailFailure.${item.reason}`, { defaultValue: t('fileOperations.thumbnailFailure.unknown') })}</span>
        {['toolMissing', 'toolIncompatible'].includes(item.reason) && <a href="/settings/external-tools#ffmpeg">{t('tools.manage')}</a>}
        {item.state !== 'failed' && <span>{t(`processing.${item.state}`)}</span>}
      </li>)}</ul>
      {!page.items.length && !cursor && <p>{t('processing.noFailures')}</p>}
      {(cursor || page.nextCursor) && <div className="processing-controls">
        <Button size="small" disabled={!cursor} onClick={() => setCursors(current => current.slice(0, -1))}>{t('processing.previous')}</Button>
        <span>{t('processing.page', { count: cursors.length })}</span>
        <Button size="small" disabled={!page.nextCursor} onClick={() => setCursors(current => [...current, page.nextCursor])}>{t('processing.next')}</Button>
      </div>}
      {space.retryable > 0 && <Button size="small"
        loading={retry === 'sending'} disabled={retry === 'accepted'} onClick={retryFailed}
        title={t('fileOperations.retrySpaceThumbnails', { space: space.spaceName })}>{t('processing.retry')}</Button>}
      {retry === 'error' && space.retryable > 0 && <p role="alert">{t('fileOperations.retrySpaceError')}</p>}
      {retry === 'accepted' && <p role="status">{t('fileOperations.retrySpaceRequested')}</p>}
    </>}
  </div>;
}

function ProcessingPanel() {
  const { t, i18n } = useTranslation();
  const [revision, setRevision] = useState(0);
  const [expanded, setExpanded] = useState<number | undefined>(() => Number(new URLSearchParams(window.location.search).get('space')) || undefined);
  const [indexTarget, setIndexTarget] = useState<IndexTarget>();
  const { user } = useAuth();
  const { message } = App.useApp();
  const [saving, setSaving] = useState(false);
  const refresh = () => setRevision(previous => previous + 1);
  const resource = useProcessingResource<Summary>('/api/library/processing', revision);
  const summary = resource?.data;
  const target = Number(new URLSearchParams(window.location.search).get('space'));
  const [selectedId, setSelectedId] = useState(target);
  const [showDetail, setShowDetail] = useState(target > 0);
  const current = summary?.spaces.find(space => space.spaceId === selectedId) ?? summary?.spaces[0];
  const targetLoaded = summary?.spaces.some(space => space.spaceId === target);
  useEffect(() => {
    if (targetLoaded) document.querySelector(`[data-processing-space="${target}"]`)?.scrollIntoView?.({ block: 'center' });
  }, [target, targetLoaded]);
  async function changeSlots(slots: number) {
    setSaving(true);
    try {
      const response = await apiFetch('/api/library/workers', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ slots }),
      });
      if (!response.ok) throw new Error();
      refresh();
    } catch { void message.error(t('indexing.error')); }
    finally { setSaving(false); }
  }
  return <div className="settings-section">
    {indexTarget && <IndexDialog target={indexTarget} onSaved={refresh} onClose={() => setIndexTarget(undefined)} />}
    <SettingSectionHeader title={t('settingsPage.sections.processing')} subtitle={t('settingsPage.processingHint')} />
    {resource?.error && <p role="alert">{t('processing.loadError')} <Button size="small" onClick={refresh}>{t('processing.reload')}</Button></p>}
    {!resource && <p role="status">{t('processing.loading')}</p>}
    {summary && <>
      <ProcessingDiagnostics spaces={summary.spaces} slots={summary.slots}
        inspect={space => setIndexTarget({ id: space.spaceId, name: space.spaceName })}
        failures={id => {
          setSelectedId(id);
          setShowDetail(true);
          setExpanded(id);
          document.querySelector<HTMLButtonElement>(`[data-processing-space="${id}"]`)?.focus();
        }} />
      <div className="settings-split">
        <div>
          <SettingGroup title={t('settingsPage.jobs')}>
            {!summary.spaces.length && <p>{t('processing.noSpaces')}</p>}
            <div>
              {summary.spaces.map(space => {
                const status = space.paused ? t('indexing.pauseState') : space.offline ? t('processing.offline')
                  : space.scanning ? t('processing.scanning') : space.running ? t('processing.runningCount', { count: space.running })
                  : space.pending ? t('processing.pendingCount', { count: space.pending }) : t('processing.idle');
                const indexed = space.diagnostics?.lastIndexed;
                return <button type="button" key={space.spaceId} data-processing-space={space.spaceId}
                  aria-pressed={space.spaceId === current?.spaceId} className="settings-choice settings-identity processing-choice"
                  onClick={() => { setSelectedId(space.spaceId); setShowDetail(true); }}>
                  <span className="settings-avatar"><FolderOutlined /></span>
                  <span className="processing-name"><strong><bdi>{space.spaceName}</bdi></strong>
                    {space.failed > 0 && !!(space.paused || space.offline || space.scanning || space.running || space.pending) && <small>{status}</small>}
                    {!!indexed && <small>{t('diagnostics.indexed')} · {new Date(indexed).toLocaleString(i18n?.resolvedLanguage, { dateStyle: 'short', timeStyle: 'short' })}</small>}
                  </span>
                  <span className="processing-state" data-error={space.failed > 0}>
                    {space.failed > 0 ? t('processing.unresolved', { count: space.failed }) : status}
                  </span>
                  <span className="settings-chevron" aria-hidden="true">›</span>
                </button>;
              })}
            </div>
          </SettingGroup>
          <SettingGroup title={t('settingsPage.controls')}>
            <div className="settings-row-list">
              {summary.slots && <SettingRow left={<>{t('indexing.slots')}<div><Typography.Text type="secondary">{t('indexing.slotsHint')}</Typography.Text></div></>}
                right={<Select aria-label={t('indexing.slots')} disabled={saving || !user?.permissions?.includes('server.config.write')}
                  value={summary.slots} onChange={changeSlots} options={[1, 2, 3, 4].map(value => ({ value, label: String(value) }))} />} />}
              <SettingRow left={t('processing.videoThumbnails')} right={<span>{t(summary.ffmpegAvailable ? 'processing.detected' : 'processing.missing')}</span>} />
              {!summary.ffmpegAvailable && <Typography.Paragraph type="secondary" className="processing-hint">{t('processing.installHint')} <a href="/settings/external-tools#ffmpeg">{t('tools.manage')}</a></Typography.Paragraph>}
            </div>
          </SettingGroup>
        </div>
        {current && <SettingsDetail title={t('settingsPage.spaceDetails')} open={showDetail && current.spaceId === selectedId}
          onClose={() => setShowDetail(false)}>
          <h2><bdi>{current.spaceName}</bdi></h2>
          <dl>
            <div><dt>{t('settingsPage.spaceStatus')}</dt><dd>{current.paused ? t('indexing.pauseState') : current.offline ? t('processing.offline')
              : current.diagnostics ? t('diagnostics.' + current.diagnostics.watch) : '—'}</dd></div>
            <div><dt>{t('diagnostics.indexed')}</dt><dd>{current.diagnostics?.lastIndexed ? new Date(current.diagnostics.lastIndexed).toLocaleString(i18n?.resolvedLanguage) : '—'}</dd></div>
            <div><dt>{t('fileOperations.jobThumbnail')}</dt><dd>{t('processing.runningCount', { count: current.running })} · {t('processing.pendingCount', { count: current.pending })}</dd></div>
            {!!current.diagnostics?.eta && <div><dt>{t('settingsPage.eta')}</dt><dd>{t(current.diagnostics.eta < 60 ? 'diagnostics.seconds' : 'diagnostics.minutes',
              { count: current.diagnostics.eta < 60 ? current.diagnostics.eta : Math.ceil(current.diagnostics.eta / 60) })}</dd></div>}
          </dl>
          <div className="processing-controls">
            <Button onClick={() => setIndexTarget({ id: current.spaceId, name: current.spaceName, settings: current.paused })}>{t('indexing.title')}</Button>
            {current.failed > 0 && <Button aria-expanded={expanded === current.spaceId} aria-controls={`processing-failures-${current.spaceId}`}
              onClick={() => setExpanded(expanded === current.spaceId ? undefined : current.spaceId)}>{t('processing.unresolved', { count: current.failed })}</Button>}
          </div>
          {expanded === current.spaceId && current.failed > 0 && <div id={`processing-failures-${current.spaceId}`}>
            <SpaceFailures key={current.spaceId} space={current} revision={revision} refresh={refresh} />
          </div>}
        </SettingsDetail>}
      </div>
    </>}
  </div>;
}

export default function FileProcessingSettings() {
  const { user } = useAuth();
  return user?.role === 'admin' ? <ProcessingPanel key={user.id} /> : null;
}
