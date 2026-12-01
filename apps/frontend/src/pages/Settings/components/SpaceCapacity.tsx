import { Tag } from 'antd';
import { useTranslation } from 'react-i18next';

export interface SpaceUsageItem {
  spaceId: number;
  spaceName: string;
  usedBytes: number;
  unavailable?: boolean;
  quotaBytes?: number;
  overQuota: boolean;
  fileBytes?: number;
  trashBytes?: number;
  reservedBytes?: number;
  availableBytes?: number | null;
}

function formatBytes(bytes: number, locale: string): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB', 'EB'];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const formatted = new Intl.NumberFormat(locale, {
    maximumFractionDigits: unit === 0 || value >= 100 ? 0 : 1,
  }).format(value);
  return `${formatted} ${units[unit]}`;
}

export function SpaceCapacity({ item }: { item: SpaceUsageItem }) {
  const { t, i18n } = useTranslation();
  const bytes = (value: number) => formatBytes(value, i18n?.resolvedLanguage ?? 'en');
  const { fileBytes, trashBytes, reservedBytes, availableBytes, quotaBytes } = item;
  const exceeded = quotaBytes != null && (item.overQuota || (reservedBytes ?? 0) > quotaBytes - item.usedBytes);
  const full = !exceeded && availableBytes === 0;
  const breakdown = fileBytes != null && trashBytes != null && reservedBytes != null
    ? [
      { key: 'files', label: t('spaceSettings.fileUsage'), value: fileBytes },
      { key: 'trash', label: t('spaceSettings.trashUsage'), value: trashBytes },
      { key: 'reserved', label: t('spaceSettings.reservedUsage'), value: reservedBytes },
    ]
    : [{ key: 'files', label: t('spaceSettings.columnUsage'), value: item.usedBytes }];
  const barSize = Math.max(quotaBytes ?? 0, item.usedBytes + (reservedBytes ?? 0));

  return (
    <div className="space-capacity">
      <div className="space-capacity-summary">
        <div className="space-capacity-available">
          <span>{t('spaceSettings.availableUpload')}</span>
          <strong className={exceeded || full ? 'space-capacity-limit-reached' : undefined}>
            {item.unavailable ? '—' : quotaBytes == null ? t('spaceSettings.unlimited') : availableBytes == null ? '—' : bytes(availableBytes)}
          </strong>
        </div>
        {item.unavailable ? <Tag>{t('spaceSettings.usageUnavailable')}</Tag>
          : exceeded ? <Tag color="error">{t('spaceSettings.overQuotaTag')}</Tag>
            : full ? <Tag color="warning">{t('spaceSettings.quotaReached')}</Tag>
              : null}
      </div>
      {!item.unavailable && quotaBytes != null && (
        <div className="space-capacity-bar" aria-hidden="true">
          {breakdown.filter(({ value }) => value > 0).map(({ key, value }) => (
            <span key={key} className={`space-capacity-segment space-capacity-${key}`} style={{ width: `${value / barSize * 100}%` }} />
          ))}
        </div>
      )}
      <dl className="space-capacity-details">
        {!item.unavailable && breakdown.map(({ key, label, value }) => (
          <div key={key}>
            <dt><span className={`space-capacity-dot space-capacity-${key}`} aria-hidden="true" />{label}</dt>
            <dd>{bytes(value)}</dd>
          </div>
        ))}
        {quotaBytes != null && (
          <div>
            <dt>{t('spaceSettings.columnQuota')}</dt>
            <dd>{bytes(quotaBytes)}</dd>
          </div>
        )}
      </dl>
    </div>
  );
}
