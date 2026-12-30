import { useState } from 'react';
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  FileOutlined,
  FolderOutlined,
  RightOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import { Button, Empty, Tooltip } from 'antd';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { formatSize } from '@/features/browse/constants';
import { layout, type Report, type Tile } from './model';
import './charts.css';

const size = (bytes: number) => formatSize(bytes).replace(/([KMGT])B$/, '$1iB');
const percent = (value: number, total: number) => {
  const n = total ? (100 * value) / total : 0;
  return n > 0 && n < 0.1 ? '<0.1%' : Number(n.toFixed(1)) + '%';
};
interface CapacityProps {
  used: number;
  quota?: number;
  trash: number;
  types: { name: string; bytes: number; count: number }[];
  onType: (key: string) => void;
  canTrash: boolean;
}

export function CapacityStrip({ used, quota, trash, types, onType, canTrash }: CapacityProps) {
  const { t, i18n } = useTranslation();
  const indexed = types.reduce((acc, item) => acc + item.bytes, 0);
  const count = types.reduce((acc, item) => acc + item.count, 0);
  const excluded = Math.max(used - indexed - trash, 0);
  const total = Math.max(used, indexed + trash);
  const scale = Math.max(1, total, quota ?? 0);
  const bars = [...types.filter((item) => item.count > 0)];
  if (excluded) bars.push({ name: 'chartExcluded', bytes: excluded, count: 0 });
  if (trash || canTrash) bars.push({ name: 'trash', bytes: trash, count: 0 });
  const title = (item: (typeof bars)[number]) =>
    [
      t('storage.' + item.name),
      size(item.bytes),
      percent(item.bytes, total),
      item.count ? t('storage.count') + ' ' + item.count.toLocaleString(i18n.language) : null,
    ]
      .filter(Boolean)
      .join(' · ');
  return (
    <section className="capacity-strip" aria-label={t('storage.usage')}>
      <div className="capacity-totals">
        <div>
          {t('storage.usage')} <b>{size(used)}</b>
          {quota != null && (
            <>
              {' '}
              / {size(quota)}{' '}
              <span className={used > quota ? 'capacity-over' : ''}>
                {t('storage.chartQuota')} {percent(used, quota)}
              </span>
            </>
          )}
        </div>
        <span>
          {t('storage.indexed')} {count.toLocaleString(i18n.language)}
          {indexed !== used && ' · ' + size(indexed)}
        </span>
      </div>
      {total > used && <small role="status">{t('storage.chartMismatch')}</small>}
      <div className="capacity-track" aria-hidden="true">
        {bars.map((item) => (
          <span
            key={item.name}
            data-type={item.name}
            title={title(item)}
            style={{ width: (100 * item.bytes) / scale + '%' }}
          />
        ))}
      </div>
      <div className="capacity-legend">
        {bars.map((item) => {
          const content = (
            <>
              <i data-type={item.name} aria-hidden="true" />
              {t('storage.' + item.name)} <span>{size(item.bytes)}</span>
            </>
          );
          return (
            <Tooltip key={item.name} title={title(item)} mouseEnterDelay={0.65} placement="bottom">
              {item.count ? (
                <button type="button" onClick={() => onType(item.name)}>
                  {content}
                </button>
              ) : item.name === 'trash' && canTrash ? (
                <Link to="/trash">{content}</Link>
              ) : (
                <span>{content}</span>
              )}
            </Tooltip>
          );
        })}
      </div>
    </section>
  );
}

interface DistributionProps {
  tiles: Tile[];
  label: (name: string) => string | undefined;
  drill: (name: string) => void;
  onFiles: () => void;
}

export function FolderDistribution({ tiles, label, drill, onFiles }: DistributionProps) {
  const { t, i18n } = useTranslation();
  const [ascending, setAscending] = useState(false);
  const [limit, setLimit] = useState(50);
  const total = tiles.reduce((sum, v) => sum + v.bytes, 0);
  const shown = ascending ? tiles.slice(-limit).reverse() : tiles.slice(0, limit);
  const leading = tiles.slice(0, 12).filter((v) => v.bytes > 0);
  const describe = (tile: Tile) =>
    [
      label(tile.name),
      size(tile.bytes),
      percent(tile.bytes, total),
      t('storage.count') + ' ' + tile.count.toLocaleString(i18n.language),
    ].join(' · ');
  if (!tiles.length)
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={t('storage.empty')} />;
  return (
    <section className="folder-distribution">
      <div className="distribution-tools">
        <Button
          type="text"
          icon={ascending ? <ArrowUpOutlined /> : <ArrowDownOutlined />}
          onClick={() => setAscending(!ascending)}
          aria-label={t('storage.chartSort')}
          aria-pressed={ascending}
        >
          {t('storage.usage')}
        </Button>
        <Button type="text" icon={<UnorderedListOutlined />} onClick={onFiles}>
          {t('storage.show')}
        </Button>
      </div>
      <div className={total ? 'distribution-columns' : 'distribution-columns distribution-empty'}>
        {total > 0 && (
          <div className="si-map" role="group" aria-label={t('storage.chartTree')}>
            {layout(leading).map((v, index) => (
              <button
                key={v.name}
                type="button"
                aria-label={describe(v)}
                title={describe(v)}
                style={{ top: v.y + '%', left: v.x + '%', width: v.w + '%', height: v.h + '%' }}
                data-tone={index % 5}
                onClick={() => drill(v.name)}
              >
                <span>{label(v.name)}</span>
                <small>
                  {size(v.bytes)} · {percent(v.bytes, total)}
                </small>
              </button>
            ))}
          </div>
        )}
        <div className="distribution-list">
          {shown.map((v) => (
            <button
              key={v.name}
              type="button"
              title={describe(v)}
              aria-label={describe(v)}
              onClick={() => drill(v.name)}
            >
              {v.name ? <FolderOutlined /> : <FileOutlined />}
              <span className="distribution-name">{label(v.name)}</span>
              <span>{size(v.bytes)}</span>
              <span className="distribution-share">{percent(v.bytes, total)}</span>
              <RightOutlined />
            </button>
          ))}
          {tiles.length > limit && (
            <Button type="text" block onClick={() => setLimit(limit + 50)}>
              {t('storage.more')}
            </Button>
          )}
        </div>
      </div>
    </section>
  );
}

export function DailyHistory({ spaces }: { spaces: Report['spaces'] }) {
  const { t } = useTranslation();
  const entries = new Map<string, { day: string; bytes: number; count: number }>();
  for (const space of spaces)
    for (const { day, bytes } of space.history) {
      const point = entries.get(day) ?? { day, count: 0, bytes: 0 };
      point.bytes += bytes;
      point.count++;
      entries.set(day, point);
    }
  const days = [...entries.values()].sort((a, b) => b.day.localeCompare(a.day)).slice(0, 90);
  if (!days.length)
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={t('storage.empty')} />;
  const peak = Math.max(1, ...days.map((v) => v.bytes));
  return (
    <section className="storage-history" aria-label={t('storage.chartHistory')}>
      <div className="history-heading">
        <b>{t('storage.chartHistory')}</b>
        <span>{t('storage.chartDaily')}</span>
      </div>
      <div className="history-plot" aria-hidden="true">
        {days
          .slice()
          .reverse()
          .map((v) => (
            <Tooltip
              key={v.day}
              title={[v.day, size(v.bytes), v.count < spaces.length ? t('storage.chartMissing') : null]
                .filter(Boolean)
                .join(' · ')}
            >
              <span
                data-partial={v.count < spaces.length}
                style={{ height: (100 * v.bytes) / peak + '%' }}
              />
            </Tooltip>
          ))}
      </div>
      <table>
        <thead>
          <tr>
            <th>{t('storage.history')}</th>
            <th>{t('storage.spaces')}</th>
            <th>{t('storage.indexed')}</th>
          </tr>
        </thead>
        <tbody>
          {days.map((v) => (
            <tr key={v.day}>
              <th scope="row">{v.day}</th>
              <td>
                {v.count} / {spaces.length}
              </td>
              <td>{size(v.bytes)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}
