import { WarningFilled } from '@ant-design/icons';
import { Button } from 'antd';
import { useTranslation } from 'react-i18next';
import type { ProcessingSpace } from './FileProcessingSettings';

export interface Diagnostic {
  watch: 'healthy' | 'degraded' | 'stopped';
  scanScope: string;
  discovered: number;
  lastIndexed?: number;
  lastProgress?: number;
  nextRetry?: number;
  perSecond?: number;
  eta?: number;
  scanStalled: boolean;
  thumbnailStalled: boolean;
}

function issues(space: ProcessingSpace) {
  const d = space.diagnostics;
  if (!d || space.paused) return [];
  if (space.offline) return ['offline'];
  return [
    d.watch !== 'healthy' && 'watchIssue',
    d.scanStalled && 'scanIssue',
    d.thumbnailStalled && 'thumbnailIssue',
    space.failed > 0 && 'failure',
  ].filter(Boolean);
}

export default function ProcessingDiagnostics({ spaces, slots, inspect, failures }: {
  spaces: ProcessingSpace[];
  slots?: number;
  inspect: (space: ProcessingSpace) => void;
  failures: (id: number) => void;
}) {
  const { t, i18n } = useTranslation();
  const date = (ms: number) => new Date(ms).toLocaleString(i18n?.resolvedLanguage);
  const alerts = spaces.map(space => ({ space, reasons: issues(space) })).filter(item => item.reasons.length);
  const running = spaces.reduce((sum, space) => sum + space.running, 0);
  const queued = spaces.reduce((sum, space) => sum + space.pending, 0);
  if (!spaces.some(space => space.diagnostics)) return null;
  return <div className="processing-diagnostics">
    {alerts.map(({ space, reasons }) => <div key={space.spaceId} className="processing-warning">
      <strong><WarningFilled /> <bdi>{space.spaceName}</bdi></strong>
      {reasons.map(key => <div key={String(key)}>{t(`diagnostics.${key}`)}</div>)}
      <div className="processing-controls">
        {space.offline && <a href="/">{t('diagnostics.explorer')}</a>}
        {!space.offline && reasons.some(key => key !== 'failure') &&
          <Button size="small" onClick={() => inspect(space)}>{t('indexing.title')}</Button>}
        {!space.offline && space.failed > 0 &&
          <Button size="small" onClick={() => failures(space.spaceId)}>{t('diagnostics.view')}</Button>}
      </div>
    </div>)}
    <details>
      <summary>{t('diagnostics.title')} · {t('diagnostics.slots', { running, slots: slots ?? '–' })} · {t('processing.pendingCount', { count: queued })}</summary>
      {spaces.map(space => {
        const d = space.diagnostics;
        if (!d) return null;
        const watch = space.paused ? t('indexing.pauseState') : space.offline ? t('processing.offline') : t(`diagnostics.${d.watch}`);
        return <section key={space.spaceId}>
          <strong><bdi>{space.spaceName}</bdi> · {watch}</strong>
          {space.scanning && <div>{t('processing.scanning')} · <bdi>{d.scanScope || '/'}</bdi> · {t('fileOperations.jobFound', { count: d.discovered })}</div>}
          <div>{t('diagnostics.indexed')} · {d.lastIndexed ? date(d.lastIndexed) : '–'}</div>
          <div>{t('fileOperations.jobThumbnail')} · {t('processing.runningCount', { count: space.running })} · {t('processing.pendingCount', { count: space.pending })}
            {!!d.perSecond && <> · {t('diagnostics.speed', { speed: Number(d.perSecond.toPrecision(2)) })}</>}
            {!!d.eta && <> · {t(d.eta < 60 ? 'diagnostics.seconds' : 'diagnostics.minutes', { count: d.eta < 60 ? d.eta : Math.ceil(d.eta / 60) })}</>}
          </div>
          {!!d.lastProgress && <div>{t('diagnostics.progress')} · {date(d.lastProgress)}</div>}
          {!!d.nextRetry && <div>{t('diagnostics.retry')} · {date(d.nextRetry)}</div>}
        </section>;
      })}
    </details>
  </div>;
}
