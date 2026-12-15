import { useId, useState } from 'react';
import { Button } from 'antd';
import { CloseOutlined, FileSearchOutlined, PictureOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import { useSpaceStore } from '@/stores/spaceStore';
import type { LibraryJob } from '../../hooks/useLibraryActivity';

const failureCodes = new Set(['toolMissing', 'toolIncompatible', 'unsupported', 'tooLarge', 'readDenied', 'timeout', 'decodeFailed']);

export default function LibraryJobRow({ job, onDismiss, offerRetry, resolved }: {
  job: LibraryJob;
  onDismiss?: () => void;
  resolved?: boolean;
  offerRetry?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const { user } = useAuth();
  const writable = useSpaceStore(state => state.spaces.some(space => space.id === job.spaceId && space.can_write_files));
  const [retry, setRetry] = useState<'idle' | 'sending' | 'sent' | 'error'>('idle');
  const countsId = useId();
  const scanning = job.kind === 'scan';
  const terminal = ['completed', 'failed', 'partial'].includes(job.status);
  const path = [job.spaceName, job.currentPath || job.scope].filter(Boolean).join(' / ');
  const processed = job.completed + job.failed;
  const counts = scanning
    ? terminal ? t('fileOperations.jobChanges', { count: job.completed }) : t('fileOperations.jobFound', { count: job.discovered })
    : t('fileOperations.jobThumbnailProgress', { processed, total: job.total });
  const time = job.finishedAt || job.startedAt;
  const showRetry = offerRetry && writable && user?.permissions.includes('file.write');
  const retryLabel = t('fileOperations.retrySpaceThumbnails', { space: job.spaceName });
  const requestRetry = async () => {
    if (!showRetry || retry === 'sending' || retry === 'sent') return;
    setRetry('sending');
    try {
      const response = await apiFetch(`/api/spaces/${job.spaceId}/jobs/retry`, { method: 'POST' });
      setRetry(response.ok ? 'sent' : 'error');
    } catch { setRetry('error'); }
  };
  const knownTotal = !scanning && job.total > 0;
  return <article className="explorer-job-row" data-worker-kind={job.kind}>
    <div className="explorer-worker-heading">
      {scanning ? <FileSearchOutlined /> : <PictureOutlined />}
      <strong>{t(scanning ? 'fileOperations.jobScan' : 'fileOperations.jobThumbnail')}</strong>
      <span className="explorer-worker-status">{resolved ? t('indexing.resolved') : t(`fileOperations.workerStatus.${job.status}`)}</span>
      {onDismiss && <Button size="small" type="text" icon={<CloseOutlined />}
        aria-label={t('fileOperations.dismissTask')} title={t('fileOperations.dismissTask')} onClick={onDismiss} />}
    </div>
    <div className="explorer-worker-path" title={path}><bdi>{path}</bdi></div>
    {!terminal && <progress className="explorer-worker-progress"
      aria-label={t(scanning ? 'fileOperations.jobScan' : 'fileOperations.jobThumbnail')} aria-valuetext={counts} aria-describedby={countsId}
      data-paused={job.status === 'paused'} max={knownTotal ? job.total : undefined} value={knownTotal ? Math.min(processed, job.total) : undefined} />}
    <small id={countsId}>{counts}
      {!terminal && knownTotal && processed < job.total && <> · {t('diagnostics.left', { count: job.total - processed })}</>}
      {!scanning && job.status === 'running' && !!job.eta && <> · {t(job.eta < 60 ? 'diagnostics.seconds' : 'diagnostics.minutes',
        { count: job.eta < 60 ? job.eta : Math.ceil(job.eta / 60) })}</>}
      {job.failed > 0 && ` · ${t('fileOperations.jobFailureCount', { count: job.failed })}`}</small>
    {job.failurePaths?.length > 0 && <details className="explorer-worker-failures">
      <summary>{t('fileOperations.jobFailedPaths')}</summary>
      <ul>{job.failurePaths.map(path => {
        const reason = job.failureReasons?.[path];
        return <li key={path}><bdi>{path}</bdi><small>
          {t(`fileOperations.thumbnailFailure.${reason && failureCodes.has(reason) ? reason : 'unknown'}`)}
        </small></li>;
      })}</ul>
    </details>}
    {showRetry && <div className="explorer-worker-retry">
      {retry === 'sent' ? <small role="status">{t('fileOperations.retrySpaceRequested')}</small> :
        <Button size="small" loading={retry === 'sending'} title={retryLabel} onClick={requestRetry}>{retryLabel}</Button>}
      {retry === 'error' && <small role="alert">{t('fileOperations.retrySpaceError')}</small>}
    </div>}
    {terminal && time && <small><time dateTime={time}>{new Date(time).toLocaleString(i18n?.resolvedLanguage)}</time></small>}
  </article>;
}
