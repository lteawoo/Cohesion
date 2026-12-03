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
  WarningOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import BottomSheet from '@/components/common/BottomSheet';
import {
  isActiveTransferStatus,
  isClearableTransferStatus,
  useTransferCenterStore,
} from '@/stores/transferCenterStore';
import { useSpaceStore } from '@/stores/spaceStore';
import type { BrowserTransferItem } from '@/stores/transferCenterStore';

import type { SpaceJobs } from '../../hooks/useSpaceJobs';

interface TransferPanelProps {
  spaceName?: string;
  jobs?: SpaceJobs;
  jobsUnavailable?: boolean;
  onRetryJobs?: () => Promise<void>;
  isMobile: boolean;
  onCancelUpload: (transferId: string) => void;
  onRetryTransfer?: (transferId: string) => void;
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
  const label = getTransferLabel(transfer, t);
  const statusText = getTransferStatusText(transfer, t);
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

function SpaceResult({ spaceName, jobs, onRetry }: {
  spaceName?: string; jobs: SpaceJobs; onRetry?: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const [retrying, setRetrying] = React.useState(false);
  const [error, setError] = React.useState(false);
  const retry = async () => {
    if (!onRetry || retrying) return;
    setRetrying(true);
    setError(false);
    try { await onRetry(); }
    catch { setError(true); }
    finally { setRetrying(false); }
  };
  return <div className="explorer-job-row">
    <small>{spaceName}</small>
    {!jobs.scanning && jobs.revision > 0 && <div>{t('fileOperations.jobIndexed', { count: jobs.discovered })}</div>}
    {!!jobs.completed && <div>{t('fileOperations.jobReady', { count: jobs.completed })}</div>}
    {!!jobs.failed && <>
      <details>
        <summary>{t('fileOperations.jobFailed', { count: jobs.failed })}</summary>
        <ul className="explorer-job-errors">{jobs.failures.map(failure => <li key={failure.path}>
          <bdi>{failure.path}</bdi><small>{t('fileOperations.jobReason')}</small>
        </li>)}</ul>
      </details>
      {onRetry && <Button size="small" loading={retrying} onClick={retry}>{t('fileOperations.jobRetry')}</Button>}
      {error && <small role="alert">{t('fileOperations.jobRetryFailed')}</small>}
    </>}
  </div>;
}

const TransferPanel: React.FC<TransferPanelProps> = ({
  isMobile, onCancelUpload, onRetryTransfer, spaceName, jobs, jobsUnavailable, onRetryJobs,
}) => {
  const { token } = theme.useToken();
  const { t } = useTranslation();
  const { transfers, isOpen, setOpen, toggleOpen, dismissTransfer, clearCompletedTransfers } = useTransferCenterStore();
  const trigger = React.useRef<HTMLButtonElement>(null);
  const instance = React.useId();
  const active = transfers.filter(item => isActiveTransferStatus(item.status));
  const recent = transfers.filter(item => !isActiveTransferStatus(item.status));
  const busy = jobs && !jobs.offline && !!(jobs.scanning || jobs.pending || jobs.running);
  const activeCount = active.length + Number(!!busy);
  const hasSpaceResult = jobs && (!!(jobs.failed || jobs.completed) || (!jobs.scanning && jobs.revision > 0));
  const hasResults = recent.length > 0 || hasSpaceResult;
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
  const folders = jobs?.folders || [];
  const panel = <section id={instance} aria-label={t('fileOperations.transferPanelTitle')}
    className={isMobile ? undefined : 'explorer-job-popover'}
    data-testid={isMobile ? 'transfer-center-mobile-sheet' : 'transfer-center-panel'}
    style={{ padding: 14, borderRadius: isMobile ? 0 : 10, border: isMobile ? undefined : `1px solid ${token.colorBorderSecondary}`,
      background: token.colorBgElevated, boxShadow: isMobile ? undefined : token.boxShadowTertiary }}>
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
      <strong style={{ flex: 1 }}>{t('fileOperations.transferPanelTitle')}</strong>
      {recent.some(item => isClearableTransferStatus(item.status)) && <Button size="small" type="text"
        data-testid="transfer-center-clear-completed" onClick={clearCompletedTransfers}>{t('fileOperations.transferClearCompleted')}</Button>}
      <Button size="small" type="text" aria-label={t('fileOperations.closeTasks')} icon={<CloseOutlined />} onClick={close} />
    </div>
    <div data-testid="transfer-center-list" style={{ overflowY: 'auto', overscrollBehavior: 'contain', maxHeight: isMobile ? '480px' : '420px' }}>
      {activeCount > 0 && <h3 className="explorer-job-group">{t('fileOperations.jobActive')}</h3>}
      {active.map(row)}
      {busy && <div className="explorer-job-row">
        <small>{spaceName}</small>
        {jobs.scanning && <div>{t('fileOperations.jobScanning', { count: jobs.discovered })}</div>}
        {!!(jobs.pending || jobs.running) && <div>{t('fileOperations.jobProcessing', { pending: jobs.pending, running: jobs.running })}</div>}
      </div>}
      {hasResults && <h3 className="explorer-job-group">{t('fileOperations.jobRecent')}</h3>}
      {recent.map(row)}
      {hasSpaceResult && <SpaceResult key={spaceName} jobs={jobs} spaceName={spaceName} onRetry={onRetryJobs} />}
      {folders.length > 0 && <details className="explorer-job-row">
        <summary>{t('fileOperations.jobFolders')}</summary>
        {folders.map(folder => <div key={folder.path}><bdi>{folder.path || spaceName}</bdi>
          <small>{t('fileOperations.jobFolderStats', { ...folder })}</small></div>)}
      </details>}
      {(jobsUnavailable || jobs?.offline) && <div className="explorer-job-row"><small>{spaceName}</small>
        {t(jobs?.offline ? 'fileOperations.jobOffline' : 'fileOperations.jobUnavailable')}</div>}
      {!activeCount && !hasResults && !jobsUnavailable && !jobs?.offline && <p className="explorer-jobs-empty">{t('fileOperations.jobEmpty')}</p>}
    </div>
  </section>;
  const single = active.length === 1 && !busy ? active[0] : undefined;
  let summary = t('fileOperations.transferPanelTitle');
  if (single?.kind === 'upload' && single.status === 'uploading') {
    summary = t('fileOperations.jobUpload', { percent: single.progressPercent });
  } else if (busy && active.length === 0) {
    summary = t(jobs.scanning ? 'fileOperations.jobIndexing' : 'fileOperations.jobThumbnails');
  } else if (activeCount) {
    summary = t('fileOperations.jobCount', { count: activeCount });
  }
  if (!activeCount && jobs?.offline) summary = t('fileOperations.jobOffline');
  else if (!activeCount && jobs?.failed) summary = t('fileOperations.jobFailureCount', { count: jobs.failed });
  const icon = activeCount ? <LoadingOutlined /> : jobs?.offline || jobs?.failed ? <WarningOutlined /> : <UnorderedListOutlined />;
  return <div className="explorer-jobs">
    <Button ref={trigger} data-testid="transfer-center-trigger" className="explorer-job-trigger" type="text"
      aria-label={t('fileOperations.transferPanelTitle')} title={summary} aria-expanded={isOpen} aria-controls={instance}
      icon={icon} onClick={toggleOpen}>{summary}</Button>
    {isMobile
      ? <BottomSheet open={isOpen} onClose={close} snapPoints={[0.76, 0.92]} initialSnapIndex={1}>{panel}</BottomSheet>
      : isOpen && panel}
  </div>;
};

export default TransferPanel;
