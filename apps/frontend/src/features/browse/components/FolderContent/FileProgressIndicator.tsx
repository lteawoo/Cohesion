import { useTranslation } from 'react-i18next';
import type { FileProgress } from '../../hooks/useFileProgress';
import { formatMediaTime } from '../../utils/formatMediaTime';
import './fileProgress.css';

export function FileProgressIndicator({ progress, album, id }: { progress: FileProgress; album?: boolean; id?: string }) {
  const { t } = useTranslation();
  const { kind, position, total } = progress;
  const label = kind === 'page' ? t('explorerProgress.reading') : t('explorerProgress.playback');
  const value = kind === 'page' ? t('explorerProgress.pages', { position, total })
    : formatMediaTime(position) + ' / ' + formatMediaTime(total);
  if (!album) return <span className="file-progress-detail" title={label}>{value}</span>;
  return <span id={id} className="file-progress-track" role="progressbar" aria-label={label}
    aria-valuemin={0} aria-valuemax={total} aria-valuenow={position} aria-valuetext={value}
    title={value}>
    <span style={{ width: (100 * position / total) + '%' }} />
    <span className="file-progress-accessible">{label} {value}</span>
  </span>;
}
