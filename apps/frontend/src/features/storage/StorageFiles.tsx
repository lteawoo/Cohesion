import { FolderOpenOutlined, LockOutlined } from '@ant-design/icons';
import { Button, Checkbox, Tooltip, Spin } from 'antd';
import { Fragment, lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { FileThumbnail } from '@/features/browse/components/FileThumbnail';
import { FileTypeIcon } from '@/features/browse/components/FileTypeIcon';
import FileSortSelect from '@/features/browse/components/FolderContent/FileSortSelect';
import { VisibleThumbnails } from '@/features/browse/components/visibleThumbnails';
import { formatSize } from '@/features/browse/constants';
import { useFileOperations } from '@/features/browse/hooks/useFileOperations';
import { getThumbnailKind } from '@/features/browse/utils/fileTypeUtils';
import type { SortConfig } from '@/features/browse/types';
import type { Entry } from './model';
import { sortRequest, sortedIndexes } from './storageSort';
import './files.css';

const FilePreview = lazy(() => import('@/features/browse/components/FilePreview/FilePreview'));
const previews = new VisibleThumbnails();
const sortKey = 'cohesion.storage.sort';
type IndexedEntry = Entry & { i: number };

function fileName(file: Entry) {
  return file.path.slice(file.path.lastIndexOf('/') + 1);
}

interface RowProps {
  file: IndexedEntry;
  spaceName: string;
  selected: boolean;
  disabled: boolean;
  readOnly?: boolean;
  keeper?: boolean;
  action?: ReactNode;
  onSelect: () => void;
  onPreview: () => void;
  onLocate: () => void;
}

export function StorageRow({
  file,
  spaceName,
  selected,
  disabled,
  keeper,
  readOnly,
  action,
  onSelect,
  onPreview,
  onLocate,
}: RowProps) {
  const { t, i18n } = useTranslation();
  const name = fileName(file);
  const folder = file.path.slice(0, file.path.lastIndexOf('/') + 1);
  const location = folder ? spaceName + ' / ' + folder.slice(0, -1) : spaceName;
  const path = spaceName + ' / ' + file.path;
  const image = getThumbnailKind(name);
  const status = keeper ? t('storage.keep') : readOnly ? t('storage.readOnly') : '';
  const modified = new Date(file.modified);
  const date = modified.toLocaleDateString(i18n.language);
  return (
    <div className="storage-file" data-selected={selected}>
      {status ? (
        <Tooltip title={status}>
          <span className="storage-file-lock" aria-hidden="true">
            <LockOutlined />
          </span>
        </Tooltip>
      ) : (
        <Checkbox
          checked={selected}
          disabled={disabled}
          onChange={onSelect}
          aria-label={t('storage.selectFile', { path })}
        />
      )}
      <button
        type="button"
        className="storage-file-open"
        title={path}
        aria-label={t('storage.previewFile', { path })}
        onClick={onPreview}
      >
        <span className="storage-file-icon" aria-hidden="true">
          {image ? (
            <FileThumbnail
              registry={previews}
              compact
              image={image}
              name={name}
              spaceId={file.spaceId}
              path={file.path}
              size={file.size}
              modified={file.modified}
            />
          ) : (
            <FileTypeIcon filename={name} size={24} />
          )}
        </span>
        <span className="storage-file-text">
          <bdi>{name}</bdi>
          <small>
            <bdi>{location}</bdi>
            {file.protected && !status && ' · ' + t('storage.protected')}
          </small>
        </span>
      </button>
      <span className="storage-file-meta">
        <span>{formatSize(file.size).replace(/([KMGT])B$/, '$1iB')}</span>
        <time
          dateTime={file.modified}
          title={modified.toLocaleString(i18n.language)}
          aria-label={t('storage.modifiedFile') + ' ' + date}
        >
          {date}
        </time>
      </span>
      {status && <span className="storage-file-status">{status}</span>}
      {action}
      <Tooltip title={t('storage.locateFile', { path })}>
        <Button
          type="text"
          icon={<FolderOpenOutlined />}
          onClick={onLocate}
          aria-label={t('storage.locateFile', { path })}
        />
      </Tooltip>
    </div>
  );
}

function initialOrder(): SortConfig {
  try {
    const [sortBy, sortOrder] = (sessionStorage.getItem(sortKey) ?? '').split(':');
    if (
      (sortBy === 'size' || sortBy === 'name' || sortBy === 'modTime') &&
      (sortOrder === 'ascend' || sortOrder === 'descend')
    ) {
      return { sortBy, sortOrder };
    }
  } catch {
    /* Storage can be disabled by the browser. */
  }
  return { sortBy: 'size', sortOrder: 'descend' };
}

interface FilesProps {
  rows: IndexedEntry[];
  row: (file: IndexedEntry) => ReactNode;
  limit: number;
  onMore: () => void;
  onSort: () => void;
}
const recentOrder = new WeakMap<Entry[], { key: string; indexes: Uint32Array }>();

function useIndexes(rows: IndexedEntry[], order: SortConfig, language: string) {
  const request = useMemo(() => {
    const key = [order.sortBy, order.sortOrder, language].join(':');
    const cached = recentOrder.get(rows);
    if (cached?.key === key) return cached;
    if (rows.length < 10000 || typeof Worker === 'undefined') {
      return { key, indexes: sortedIndexes(sortRequest(rows, order, language)) };
    }
    return { key, indexes: null };
  }, [rows, order, language]);
  const [result, setResult] = useState<{ request: typeof request; indexes: Uint32Array }>();
  useEffect(() => {
    if (request.indexes) return;
    const data = sortRequest(rows, order, language);
    let worker: Worker | undefined;
    function finish(indexes: Uint32Array) {
      worker?.terminate();
      recentOrder.set(rows, { key: request.key, indexes });
      setResult({ request, indexes });
    }
    try {
      worker = new Worker(new URL('./storageSort.worker.ts', import.meta.url), { type: 'module' });
      worker.onmessage = (e: MessageEvent<Uint32Array>) => finish(e.data);
      worker.onerror = () => finish(sortedIndexes(data));
      worker.postMessage(data);
    } catch {
      const timer = window.setTimeout(() => finish(sortedIndexes(data)), 0);
      return () => {
        window.clearTimeout(timer);
        worker?.terminate();
      };
    }
    return () => worker?.terminate();
  }, [request, rows, order, language]);
  return request.indexes ?? (result?.request === request ? result.indexes : null);
}

export function StorageFiles({ rows, row, limit, onMore, onSort }: FilesProps) {
  const { t, i18n } = useTranslation();
  const [order, setOrder] = useState(initialOrder);
  const indexes = useIndexes(rows, order, i18n.language);

  function changeOrder(value: SortConfig) {
    onSort();
    setOrder(value);
    try {
      sessionStorage.setItem(sortKey, value.sortBy + ':' + value.sortOrder);
    } catch {
      /* Sorting still works without browser storage. */
    }
  }

  if (!rows.length) return <p role="status">{t('storage.empty')}</p>;
  return (
    <>
      <div className="storage-files-sort">
        <span>
          {t('storage.count')} {rows.length.toLocaleString(i18n.language)}
        </span>
        <FileSortSelect value={order} onChange={changeOrder} />
      </div>
      {indexes ? (
        Array.from(indexes.subarray(0, limit), (i) => (
          <Fragment key={rows[i].i}>{row(rows[i])}</Fragment>
        ))
      ) : (
        <div role="status" aria-busy="true" className="storage-files-sort">
          <Spin size="small" />
        </div>
      )}
      {indexes && rows.length > limit && (
        <Button block type="text" onClick={onMore}>
          {t('storage.more')}
        </Button>
      )}
    </>
  );
}

export function StoragePreview({ file, onClose }: { file: Entry; onClose: () => void }) {
  const { handleFileDownload } = useFileOperations('');
  const node = {
    path: file.path,
    name: fileName(file),
    modTime: file.modified,
    size: file.size,
    isDir: false,
  };
  return (
    <Suspense fallback={<Spin delay={150} fullscreen />}>
      <FilePreview
        file={node}
        spaceId={file.spaceId}
        onClose={onClose}
        onNavigate={() => {}}
        onDownload={() => void handleFileDownload(file.spaceId, node)}
      />
    </Suspense>
  );
}
