import { storagePathName } from '@/features/externalStorage/drivePath';
import type { StorageKind } from '@/features/externalStorage/api';
import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Dropdown } from 'antd';
import { EllipsisOutlined, FolderOutlined, RightOutlined, SearchOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import type { FileNode } from '../../types';
import { formatSize } from '../../constants';
import './explorerStatus.css';

interface Props {
  spaceName?: string;
  storageKind?: StorageKind;
  path: string;
  search?: string;
  selection: FileNode[];
  onNavigate: (path: string) => void;
  children: ReactNode;
}

function FolderPath({ spaceName, path, onNavigate, storageKind }: Pick<Props, 'spaceName' | 'path' | 'onNavigate' | 'storageKind'>) {
  const { t } = useTranslation();
  const viewport = useRef<HTMLElement>(null);
  const measure = useRef<HTMLSpanElement>(null);
  const [compact, setCompact] = useState(false);
  const rawParts = path.split('/').filter(Boolean);
  const names = [spaceName || '', ...rawParts.map(part => storagePathName(part, storageKind))];
  const current = names.at(-1);
  const full = names.join(' / ');
  const toPath = (index: number) => rawParts.slice(0, index).join('/');
  useLayoutEffect(() => {
    const container = viewport.current;
    const width = measure.current;
    if (!container || !width) return;
    const update = () => setCompact(width.scrollWidth > container.clientWidth);
    update();
    const observer = new ResizeObserver(update);
    observer.observe(container);
    observer.observe(width);
    return () => observer.disconnect();
  }, [full]);
  return (
    <nav ref={viewport} className="explorer-path" aria-label={t('folderContent.currentPath')}>
      <span ref={measure} className="explorer-path-measure" aria-hidden>
        <FolderOutlined />
        {names.slice(0, -1).map((name, i) => <span className="explorer-path-parent-segment" key={i}>
          <span className="explorer-path-measure-name">{name}</span><RightOutlined />
        </span>)}
        <span>{current}</span>
      </span>
      {compact && names.length > 1 ? (
        <Dropdown trigger={['click']} placement="topLeft" menu={{
          items: names.slice(0, -1).map((label, i) => ({ key: String(i), label: <bdi>{label}</bdi> })),
          onClick: ({ key }: { key: string }) => onNavigate(toPath(Number(key))),
        }} rootClassName="explorer-path-menu">
          <button type="button" className="explorer-path-parent" title={t('folderContent.parentLocations')}
            aria-label={t('folderContent.parentLocations')}><EllipsisOutlined /></button>
        </Dropdown>
      ) : spaceName && <FolderOutlined aria-hidden />}
      {!compact && names.slice(0, -1).map((name, i) => (
        <span className="explorer-path-parent-segment" key={i}>
          <button type="button" onClick={() => onNavigate(toPath(i))}><bdi>{name}</bdi></button>
          <RightOutlined aria-hidden />
        </span>
      ))}
      <bdi className="explorer-path-current" title={full} aria-current="location">{current}</bdi>
    </nav>
  );
}

export default function ExplorerStatusBar({ spaceName, storageKind, path, search, selection, onNavigate, children }: Props) {
  const { t } = useTranslation();
  const single = selection.length === 1 ? selection[0] : undefined;
  const summary = useMemo(() => {
    let folders = 0;
    let total = 0;
    for (const file of selection) {
      if (file.isDir) folders++;
      else if (!folders) total += file.size;
    }
    return { folders, files: selection.length - folders, size: !folders && selection.length ? formatSize(total) : undefined };
  }, [selection]);
  const selectionLabel = single?.name ?? [
    summary.files && t('folderContent.selectedFiles', { count: summary.files }),
    summary.folders && t('folderContent.selectedFolders', { count: summary.folders }),
  ].filter(Boolean).join(', ');

  return (
    <footer data-path-bar="true" data-selection-exclude="true" className="explorer-status"
      onPointerDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()}
      onContextMenu={event => { event.preventDefault(); event.stopPropagation(); }}>
      {selection.length > 0 && <div data-testid="selection-info" className="explorer-selection-info" role="status">
        <bdi title={selectionLabel}>{selectionLabel}</bdi>
        {summary.size && <span> · {summary.size}</span>}
      </div>}
      <div className="explorer-status-main">
        {search !== undefined ? (
          <nav className="explorer-path" aria-label={t('folderContent.currentPath')}>
            <SearchOutlined aria-hidden /><span className="explorer-path-current" title={search}>
              {t('folderContent.searchBreadcrumb')}{search && ` / ${search}`}
            </span>
          </nav>
        ) : <FolderPath storageKind={storageKind} spaceName={spaceName} path={path} onNavigate={onNavigate} />}
        {children}
      </div>
    </footer>
  );
}
