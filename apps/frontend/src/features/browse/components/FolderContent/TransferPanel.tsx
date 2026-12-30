import { Link } from "react-router";
import { useStorageJob } from "@/features/storage/useStorageJob";
import { useAuth } from '@/features/auth/useAuth';
import React from 'react';
import {
  Button,
  Progress,
  Tag,
  Typography,
  theme,
} from 'antd';
import {
  CloseOutlined,
  DownloadOutlined,
  StopOutlined,
  LoadingOutlined,
  UnorderedListOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import LibraryJobRow from './LibraryJobRow';
import { useWorkerHistory } from '../../hooks/useWorkerHistory';
import BottomSheet from '@/components/common/BottomSheet';
import {
  isActiveTransferStatus,
  isClearableTransferStatus,
  useTransferCenterStore,
} from '@/stores/transferCenterStore';
import { useSpaceStore } from '@/stores/spaceStore';
import type { BrowserTransferItem, UploadTransferItem } from '@/stores/transferCenterStore';

import type { LibraryActivity, LibraryJob } from '../../hooks/useLibraryActivity';

interface TransferPanelProps {
  activity?: LibraryActivity;
  activityUnavailable?: boolean;
  activityLoading?: boolean;
  isMobile: boolean;
  onCancelUpload: (transferId: string) => void;
  onRetryTransfer?: (transferId: string, source?: File) => void;
}

function formatTransferName(name: string, maxLength = 32): string {
  if (name.length <= maxLength) {
    return name;
  }

  const extensionIndex = name.lastIndexOf('.');
  const hasVisibleExtension = extensionIndex > 0 && name.length-extensionIndex <= 10;
  if (!hasVisibleExtension) {
    return `${name.slice(0, Math.max(0, maxLength - 3))}...`;
  }

  const namePart = name.slice(0, extensionIndex);
  const extension = name.slice(extensionIndex);
  const visibleNameChars = Math.max(8, maxLength - extension.length - 3);
  if (namePart.length <= visibleNameChars) {
    return name;
  }

  const prefixLength = Math.max(5, Math.ceil(visibleNameChars * 0.7));
  const suffixLength = Math.max(3, visibleNameChars - prefixLength);
  return `${namePart.slice(0, prefixLength)}...${namePart.slice(namePart.length - suffixLength)}${extension}`;
}

function getTransferLabel(
  transfer: BrowserTransferItem,
  t: (key: string) => string
): { color: string; text: string } | null {
  if (transfer.kind === 'download' && transfer.status === 'running') {
    return { color: 'processing', text: t('fileOperations.transferStatusRequesting') };
  }
  switch (transfer.status) {
    case 'uploading':
      return { color: 'processing', text: t('fileOperations.transferStatusUploading') };
    case 'queued':
      return { color: 'default', text: t('fileOperations.transferStatusQueued') };
    case 'running':
      return { color: 'processing', text: t('fileOperations.transferStatusPreparing') };
    case 'ready':
      return { color: 'success', text: t('fileOperations.transferStatusReady') };
    case 'completed':
      return { color: 'success', text: t('fileOperations.transferStatusCompleted') };
    case 'handed_off':
      return { color: 'success', text: t('fileOperations.transferStatusHandedOff') };
    case 'failed':
      return { color: 'error', text: t('fileOperations.transferStatusFailed') };
    case 'expired':
      return { color: 'warning', text: t('fileOperations.transferStatusExpired') };
    case 'canceled':
      return { color: 'default', text: t('fileOperations.transferStatusCanceled') };
    default:
      return { color: 'default', text: transfer.status };
  }
}

function getTransferStatusText(transfer: BrowserTransferItem, t: (key: string) => string): string {
  const label = getTransferLabel(transfer, t);
  return label?.text ?? transfer.status;
}

function getTransferProgressPercent(transfer: BrowserTransferItem): number {
  if (transfer.kind === 'upload') {
    return transfer.progressPercent;
  }
  if (transfer.kind === 'download' && typeof transfer.total === 'number' && transfer.total > 0) {
    const loaded = transfer.loaded ?? 0;
    return Math.min(100, Math.round((loaded / transfer.total) * 100));
  }
  if (transfer.kind === 'archive' && transfer.totalItems > 0) {
    return Math.min(100, Math.round((transfer.processedItems / transfer.totalItems) * 100));
  }
  if (transfer.kind === 'archive' && transfer.totalSourceBytes > 0) {
    return Math.min(100, Math.round((transfer.processedSourceBytes / transfer.totalSourceBytes) * 100));
  }
  return transfer.status === 'completed' || transfer.status === 'ready' || transfer.status === 'handed_off' ? 100 : 0;
}

function getTransferProgressPresentation(transfer: BrowserTransferItem): {
  percent: number;
  progressStatus: 'normal' | 'exception' | 'active' | 'success';
  showInfo: boolean;
  indeterminate: boolean;
} {
  const percent = getTransferProgressPercent(transfer);

  if (transfer.status === 'failed' || transfer.status === 'expired' || transfer.status === 'canceled') {
    return {
      percent,
      progressStatus: 'exception',
      showInfo: transfer.kind !== 'download',
      indeterminate: false,
    };
  }

  if (transfer.kind === 'download' && transfer.status === 'running') {
    return {
      percent: 0,
      progressStatus: 'active',
      showInfo: false,
      indeterminate: true,
    };
  }

  if (transfer.status === 'completed' || transfer.status === 'ready' || transfer.status === 'handed_off') {
    return {
      percent,
      progressStatus: 'success',
      showInfo: transfer.kind !== 'download',
      indeterminate: false,
    };
  }

  return {
    percent,
    progressStatus: transfer.status === 'uploading' || transfer.status === 'running' ? 'active' : 'normal',
    showInfo: transfer.kind !== 'download',
    indeterminate: false,
  };
}

function TransferRow({
  transfer,
  onCancelUpload,
  onRetryTransfer,
  onDismiss,
}: {
  transfer: BrowserTransferItem;
  onCancelUpload: (transferId: string) => void;
  onRetryTransfer?: (transferId: string) => void;
  onDismiss: (transferId: string) => void;
}): React.ReactElement {
  const { token } = theme.useToken();
  const { t } = useTranslation();
  const paused = useTransferCenterStore(state => state.uploadsPaused)
    && transfer.kind === 'upload' && isActiveTransferStatus(transfer.status);
  const label = paused ? { color: 'default', text: t('fileOperations.workerStatus.paused') } : getTransferLabel(transfer, t);
  const statusText = paused ? label?.text : getTransferStatusText(transfer, t);
  const canWriteDestination = useSpaceStore(state => state.spaces.some(space => space.id === transfer.spaceId && space.can_write_files));
  const canResume = canWriteDestination && transfer.kind === 'upload' && Boolean(transfer.resume) && transfer.status === 'failed';
  const canCancel = canResume || (
    (transfer.kind === 'upload' && (transfer.status === 'queued' || transfer.status === 'uploading'))
    || (transfer.kind === 'archive' && (transfer.status === 'queued' || transfer.status === 'running'))
    || (transfer.kind === 'download' && transfer.status === 'running')
  );
  const canDismiss = !canResume && !isActiveTransferStatus(transfer.status);
  const canRetry = (canResume && Boolean(onRetryTransfer)) || Boolean(
    onRetryTransfer
    && transfer.kind === 'archive'
    && (transfer.status === 'failed' || transfer.status === 'expired' || transfer.status === 'canceled')
  );
  const progress = getTransferProgressPresentation(transfer);
  const displayName = formatTransferName(transfer.name);
  const transferIcon = transfer.kind === 'upload'
    ? <UploadOutlined style={{ color: token.colorPrimary }} />
    : <DownloadOutlined style={{ color: token.colorPrimary }} />;

  return (
    <div
      key={transfer.id}
      className="explorer-job-row"
    >
      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ minWidth: 0, flex: 1 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
            <span aria-hidden>{transferIcon}</span>
            <Typography.Text
              strong
              title={transfer.name}
              style={{
                minWidth: 0,
                flex: 1,
                whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis',
              }}
            >
              {displayName}
            </Typography.Text>
            {label ? <Tag color={label.color}>{label.text}</Tag> : null}
          </div>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          {canCancel ? (
            <Button
              size="small"
              icon={<StopOutlined />}
              onClick={() => onCancelUpload(transfer.id)}
            >
              {t('fileOperations.cancelTransfer')}
            </Button>
          ) : null}
          {canRetry ? (
            <Button
              size="small"
              onClick={() => onRetryTransfer?.(transfer.id)}
            >
              {t(canResume ? 'fileOperations.resumeUpload' : 'fileOperations.retryTransfer')}
            </Button>
          ) : null}
          {canDismiss ? (
            <Button
              size="small"
              type="text"
              icon={<CloseOutlined />}
              aria-label={t('fileOperations.dismissTask')}
              onClick={() => onDismiss(transfer.id)}
            />
          ) : null}
        </div>
      </div>

      <div style={{ marginTop: 12 }}>
        {progress.indeterminate ? (
          <div
            aria-busy="true"
            aria-valuetext={statusText}
            role="progressbar"
            style={{
              position: 'relative',
              height: 6,
              borderRadius: 999,
              overflow: 'hidden',
              background: token.colorFillSecondary ?? token.colorBorderSecondary,
            }}
          >
            <div
              style={{
                width: '36%',
                height: '100%',
                borderRadius: 999,
                background: token.colorPrimary,
              }}
            />
          </div>
        ) : (
          <Progress
            percent={progress.percent}
            status={progress.progressStatus}
            showInfo={progress.showInfo}
            size="small"
            format={(percent) => `${percent ?? 0}%`}
          />
        )}
        {transfer.message ? (
          <Typography.Text type="secondary" style={{ display: 'block', marginTop: 2 }}>
            {transfer.message}
          </Typography.Text>
        ) : null}
      </div>
    </div>
  );
}

function resultTime(item: LibraryJob | BrowserTransferItem): number {
  return 'scope' in item ? Date.parse(item.finishedAt || item.startedAt) : item.updatedAt;
}

const TransferPanel: React.FC<TransferPanelProps> = ({
  isMobile, onCancelUpload, onRetryTransfer, activity, activityUnavailable, activityLoading,
}) => {
  const { token } = theme.useToken();
  const { t } = useTranslation();
  const { transfers, isOpen, setOpen, toggleOpen, dismissTransfer, clearCompletedTransfers,
    uploadsPaused, setUploadsPaused, runtime } = useTransferCenterStore();
  const spaces = useSpaceStore(state => state.spaces);
  const [skipped, setSkipped] = React.useState(false);
  const trigger = React.useRef<HTMLButtonElement>(null);
  const instance = React.useId();
  const active = transfers.filter(item => isActiveTransferStatus(item.status));
  const recent = transfers.filter(item => !isActiveTransferStatus(item.status));
  const hasUploads = active.some(item => item.kind === 'upload');
  const archives = recent.filter(item => item.kind === 'archive' && item.status === 'failed' && item.spaceId && item.requestedPaths?.length);
  const uploads = recent.filter((item): item is UploadTransferItem => item.kind === 'upload' && item.status === 'failed' && !!item.resume
    && spaces.some(space => space.id === item.spaceId && space.can_write_files));
  const retryUploads = () => {
    const input = document.createElement('input');
    input.type = 'file';
    input.multiple = true;
    input.onchange = () => {
      const current = useTransferCenterStore.getState();
      if (current.runtime !== runtime || runtime.session.signal.aborted) return;
      const files = Array.from(input.files ?? []);
      let matched = 0;
      for (const item of uploads) {
        const matches = files.filter(file => file.name === item.name && file.size === item.total
          && file.lastModified === item.resume?.lastModified);
        if (matches.length !== 1 || uploads.some(other => other !== item && other.name === item.name
          && other.total === item.total && other.resume?.lastModified === item.resume?.lastModified)) continue;
        if (!current.transfers.includes(item) || !useSpaceStore.getState().spaces.some(space =>
          space.id === item.spaceId && space.can_write_files)) continue;
        onRetryTransfer?.(item.id, matches[0]);
        matched++;
      }
      setSkipped(matched !== files.length || matched !== uploads.length);
    };
    input.click();
  };
  const storage = useStorageJob(true);
  const [dismissedStorage, setDismissedStorage] = React.useState<string>();
  const analysis = storage.job?.state !== "idle" && storage.job?.id !== dismissedStorage ? storage.job : undefined;
  const analyzing = analysis?.state === "running";
  const workers = activity?.active ?? [];
  const { user } = useAuth();
  const pausedSpaces = activity?.spaces.filter(space => space.paused && !space.offline) ?? [];
  const issues = activity?.spaces.filter(space => space.unresolved || (space.offline && space.connection !== 'checking')) ?? [];
  const issueCount = issues.reduce((sum, space) => sum + (space.unresolved ?? 0) + Number(space.offline && space.connection !== 'checking'), 0);
  const resolved = (job: LibraryJob) => {
    const space = activity?.spaces.find(s => s.spaceId === job.spaceId);
    return (job.status === 'partial' || job.status === 'failed') && !!space &&
      (job.kind === 'scan' ? !space.offline : space.unresolved === 0);
  };
  const activeCount = active.length + workers.length + Number(analyzing);
  const { recentJobs, dismissJob, clearJobs } = useWorkerHistory(activity?.recent ?? []);
  const history = [...recent, ...recentJobs].sort((a, b) => resultTime(b) - resultTime(a));
  // The retry endpoint requeues the space. Offer it once, on its newest failed thumbnail batch.
  const retryable = new Map<number, string>();
  for (const job of recentJobs) {
    if (!resolved(job) && job.kind === 'thumbnail' && (job.status === 'failed' || job.status === 'partial') && !retryable.has(job.spaceId)) {
      retryable.set(job.spaceId, job.id);
    }
  }
  const clearFinished = () => {
    if (analysis && !analyzing) setDismissedStorage(analysis.id);
    clearCompletedTransfers();
    clearJobs();
  };
  const close = React.useCallback(() => {
    setOpen(false);
    trigger.current?.focus();
  }, [setOpen]);
  React.useEffect(() => {
    if (!isOpen) return;
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) close();
    };
    document.addEventListener('keydown', escape);
    return () => document.removeEventListener('keydown', escape);
  }, [isOpen, close]);
  const row = (transfer: BrowserTransferItem) => <TransferRow key={transfer.id} transfer={transfer}
    onCancelUpload={onCancelUpload} onRetryTransfer={onRetryTransfer} onDismiss={dismissTransfer} />;

  const panel = <section id={instance} aria-label={t('fileOperations.transferPanelTitle')}
    className={isMobile ? undefined : 'explorer-job-popover'}
    data-testid={isMobile ? 'transfer-center-mobile-sheet' : 'transfer-center-panel'}
    style={{ padding: 14, borderRadius: isMobile ? 0 : 10, border: isMobile ? undefined : `1px solid ${token.colorBorderSecondary}`,
      background: token.colorBgElevated, color: token.colorText, fontFamily: token.fontFamily,
      fontSize: isMobile ? token.fontSize : token.fontSizeSM, lineHeight: token.lineHeight,
      '--worker-progress-track': token.colorFillSecondary, '--worker-progress-fill': token.colorTextSecondary,
      '--ant-color-text-secondary': token.colorTextSecondary, '--ant-color-border-secondary': token.colorBorderSecondary,
      boxShadow: isMobile ? undefined : token.boxShadowTertiary } as React.CSSProperties}>
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
      <strong style={{ flex: 1 }}>{t('fileOperations.transferPanelTitle')}</strong>
      {((analysis && !analyzing) || recentJobs.length > 0 || recent.some(item => isClearableTransferStatus(item.status))) && <Button size="small" type="text"
        data-testid="transfer-center-clear-completed" onClick={clearFinished}>{t('fileOperations.transferClearCompleted')}</Button>}
      <Button size="small" type="text" aria-label={t('fileOperations.closeTasks')} icon={<CloseOutlined />} onClick={close} />
    </div>
    <div data-testid="transfer-center-list" style={{ overflowY: 'auto', overscrollBehavior: 'contain', maxHeight: isMobile ? '480px' : '420px' }}>
      {(hasUploads || (onRetryTransfer && (uploads.length > 1 || archives.length > 1))) &&
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginBottom: 8 }}>
          {hasUploads && <Button size="small" onClick={() => setUploadsPaused(!uploadsPaused)}>
            {t(uploadsPaused ? 'fileOperations.continueUploads' : 'fileOperations.pauseUploads')}
          </Button>}
          {onRetryTransfer && uploads.length > 1 && <Button size="small" onClick={retryUploads}>{t('fileOperations.retryUploads')}</Button>}
          {onRetryTransfer && archives.length > 1 && <Button size="small" onClick={() => archives.forEach(item => onRetryTransfer(item.id))}>
            {t('fileOperations.retryArchives')}
          </Button>}
        </div>}
      {uploadsPaused && <p role="status">{t('fileOperations.pauseBoundary')}</p>}
      {skipped && uploads.length > 0 && <p role="status">{t('fileOperations.retrySkipped')}</p>}
      {issueCount > 0 && <h3 className="explorer-job-group">{t('indexing.attention', { count: issueCount })}</h3>}
      {issues.map(space => <div className="explorer-job-row" key={space.spaceId}>
        <bdi>{space.spaceName}</bdi>
        {space.offline && <div>{t(space.paused ? 'indexing.pauseState' : space.connection === 'changed' ? 'spaceConnection.changed' : 'spaceConnection.offline')}</div>}
        {!!space.unresolved && <div>{t('processing.unresolved', { count: space.unresolved })}</div>}
        {user?.role === 'admin' && <a target="_blank" rel="noopener noreferrer" href={'/settings/processing?space=' + space.spaceId}>{t('indexing.details')}</a>}
      </div>)}
      {pausedSpaces.map(space => <div key={'paused-' + space.spaceId} className="explorer-job-row">
        <bdi>{space.spaceName}</bdi> · {t('indexing.pauseState')}
      </div>)}
      {!!active.length && <h3 className="explorer-job-group">{t('indexing.transfers')}</h3>}
      {active.map(row)}
      {(!!workers.length || analyzing) && <h3 className="explorer-job-group">{t('indexing.workers')}</h3>}
      {analysis && <div className="explorer-job-row">
        <Link to="/storage" onClick={close}>{t("storage.title")}</Link> · {analyzing
          ? analysis.done.toLocaleString() + " / " + analysis.total.toLocaleString()
          : t(analysis.state === "ready" ? "fileOperations.workerStatus.completed" : "storage." + analysis.state)}
        {analyzing && <Button size="small" type="text" loading={storage.busy} onClick={() => void storage.run("DELETE")}>{t("storage.stop")}</Button>}
        {(storage.error || storage.pollError) && <div role="status">{t("storage." + (storage.error || "reconnecting"))}</div>}
      </div>}
      {workers.map(job => <LibraryJobRow key={job.id} job={job} />)}
      {history.length > 0 && <h3 className="explorer-job-group">{t('fileOperations.jobRecent')}</h3>}
      {history.map(item => 'scope' in item ? <LibraryJobRow key={`worker-${item.id}`} job={item}
        resolved={resolved(item)} offerRetry={retryable.get(item.spaceId) === item.id} onDismiss={() => dismissJob(item.id)} /> : row(item))}
      {activityUnavailable && <p className="explorer-jobs-empty" role="status">{t('fileOperations.jobUnavailable')}</p>}
      {activityLoading && <p className="explorer-jobs-empty" role="status">{t('fileOperations.jobLoading')}</p>}
      {!analysis && !pausedSpaces.length && !issueCount && !activeCount && !history.length && !activityLoading && !activityUnavailable &&
        <p className="explorer-jobs-empty">{t('fileOperations.jobEmpty')}</p>}
    </div>
  </section>;
  const single = activeCount === 1 ? active[0] : undefined;
  const runningWorker = workers.find(job => job.status === 'running');
  let summary = t('fileOperations.transferPanelTitle');
  if (single?.kind === 'upload' && single.status === 'uploading') {
    summary = t('fileOperations.jobUpload', { percent: single.progressPercent });
  } else if (analyzing && activeCount === 1) {
    summary = t("storage.title") + " · " + analysis.done.toLocaleString() + " / " + analysis.total.toLocaleString();
  } else if (runningWorker) {
    summary = runningWorker.kind === 'scan'
      ? t('fileOperations.jobIndexing', { count: runningWorker.discovered })
      : t('fileOperations.jobThumbnails', { processed: runningWorker.completed + runningWorker.failed, total: runningWorker.total });
  } else if (activeCount) {
    summary = t('fileOperations.jobCount', { count: activeCount });
  }
  let state: 'busy' | 'waiting' | 'failure' | 'success' | 'idle' = 'idle';
  if (activeCount) {
    state = !analyzing && active.every(item => uploadsPaused && item.kind === 'upload') && workers.every(job => job.status === 'paused') ? 'waiting' : 'busy';
    if (state === 'waiting') summary = t('fileOperations.workerStatus.paused');
  } else if (issueCount || history.some(job => ['failed', 'partial', 'expired'].includes(job.status) && !('scope' in job && resolved(job)))) {
    state = 'failure';
    summary = t('fileOperations.recentTasksFailed');
  } else if (pausedSpaces.length) {
    state = 'waiting';
    summary = t('indexing.pauseState');
  } else if (history.length && ['completed', 'handed_off', 'ready'].includes(history[0].status)) {
    state = 'success';
    const latest = history[0];
    summary = 'scope' in latest ? t('fileOperations.recentTaskCompleted') : getTransferStatusText(latest, t);
  }
  if (issueCount) summary = (activeCount ? summary + ' · ' : '') + t('indexing.attention', { count: issueCount });
  const title = t('fileOperations.transferPanelTitle');
  const accessibleSummary = summary.startsWith(title) ? summary : `${title} · ${summary}`;
  let icon = <UnorderedListOutlined />;
  if (state === 'busy') icon = <LoadingOutlined />;
  if (state === 'failure' || state === 'success') icon = <span className="explorer-job-dot" aria-hidden
    style={{ backgroundColor: state === 'failure' ? token.colorError : token.colorSuccess }} />;
  return <div className="explorer-jobs">
    <Button ref={trigger} data-testid="transfer-center-trigger" data-state={state} className="explorer-job-trigger" type="text"
      aria-label={accessibleSummary} title={accessibleSummary} aria-expanded={isOpen} aria-controls={instance}
      icon={icon} onClick={toggleOpen}>{summary}</Button>
    {isMobile
      ? <BottomSheet label={t('fileOperations.transferPanelTitle')} open={isOpen} onClose={close} snapPoints={[0.76, 0.92]} initialSnapIndex={1}>{panel}</BottomSheet>
      : isOpen && panel}
  </div>;
};

export default TransferPanel;
