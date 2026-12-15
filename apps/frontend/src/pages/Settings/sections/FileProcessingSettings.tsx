import { useEffect, useRef, useState } from 'react';
import { IndexDialog, type IndexTarget } from '@/features/space/IndexDialog';
import { Button, Typography, Select, App } from 'antd';
import { useTranslation } from 'react-i18next';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingRow from '../components/SettingRow';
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
  const { t } = useTranslation();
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
  return <div className="settings-section settings-section--compact">
    {indexTarget && <IndexDialog target={indexTarget} onSaved={refresh} onClose={() => setIndexTarget(undefined)} />}
    <SettingSectionHeader title={t('settingsPage.sections.processing')} />
    {resource?.error && <p role="alert">{t('processing.loadError')} <Button size="small" onClick={refresh}>{t('processing.reload')}</Button></p>}
    {!resource && <p role="status">{t('processing.loading')}</p>}
    {summary && <>
      <ProcessingDiagnostics spaces={summary.spaces} slots={summary.slots}
        inspect={space => setIndexTarget({ id: space.spaceId, name: space.spaceName })}
        failures={id => {
          setExpanded(id);
          document.querySelector<HTMLButtonElement>(`[aria-controls="processing-failures-${id}"]`)?.focus();
        }} />
      <div className="settings-row-list">
        {summary.slots && <SettingRow left={<>{t('indexing.slots')}<div><Typography.Text type="secondary">{t('indexing.slotsHint')}</Typography.Text></div></>}
          right={<Select aria-label={t('indexing.slots')} disabled={saving || !user?.permissions?.includes('server.config.write')}
            value={summary.slots} onChange={changeSlots} options={[1, 2, 3, 4].map(value => ({ value, label: String(value) }))} />} />}
        <SettingRow left={t('processing.videoThumbnails')} right={<span>{t(summary.ffmpegAvailable ? 'processing.detected' : 'processing.missing')}</span>} />
        {!summary.ffmpegAvailable && <Typography.Paragraph type="secondary" className="processing-hint">{t('processing.installHint')} <a href="/settings/external-tools#ffmpeg">{t('tools.manage')}</a></Typography.Paragraph>}
      </div>
      <SettingGroup title={t('processing.spaces')}>
        {!summary.spaces.length && <p>{t('processing.noSpaces')}</p>}
        <div className="settings-row-list">
          {summary.spaces.map(space => {
            const open = expanded === space.spaceId && space.failed > 0;
            const states = [
              space.paused && t('indexing.pauseState'), space.offline && t('processing.offline'), space.scanning && t('processing.scanning'),
              space.pending > 0 && t('processing.pendingCount', { count: space.pending }),
              space.running > 0 && t('processing.runningCount', { count: space.running }),
            ].filter(Boolean);
            return <section key={space.spaceId} data-processing-space={space.spaceId}>
              <SettingRow left={<bdi>{space.spaceName}</bdi>} right={<div className="processing-controls">
                <span>{states.join(' · ') || (!space.failed && t('processing.idle'))}</span>
                <Button size="small" onClick={() => setIndexTarget({ id: space.spaceId, name: space.spaceName, settings: space.paused })}>{t('indexing.title')}</Button>
                {space.failed > 0 && <Button size="small" aria-expanded={open} aria-controls={`processing-failures-${space.spaceId}`}
                  onClick={() => setExpanded(open ? undefined : space.spaceId)}>{t('processing.unresolved', { count: space.failed })}</Button>}
              </div>} />
              {open && <div id={`processing-failures-${space.spaceId}`}>
                <SpaceFailures space={space} revision={revision} refresh={refresh} />
              </div>}
            </section>;
          })}
        </div>
      </SettingGroup>
    </>}
  </div>;
}

export default function FileProcessingSettings() {
  const { user } = useAuth();
  return user?.role === 'admin' ? <ProcessingPanel key={user.id} /> : null;
}
