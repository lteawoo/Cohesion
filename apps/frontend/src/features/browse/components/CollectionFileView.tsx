import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { MouseEvent, ReactNode } from 'react';
import { Button, Dropdown, Grid } from 'antd';
import type { MenuProps } from 'antd';
import { CloseOutlined, DownloadOutlined, FolderOpenOutlined, MoreOutlined, SelectOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import type { SearchFileResult } from '@/features/search/types';
import { useContextMenuStore } from '@/stores/contextMenuStore';
import { formatSize, type FavoriteAction } from '../constants';
import { useBoxSelection } from '../hooks/useBoxSelection';
import { useExplorerProgress } from '../hooks/useExplorerProgress';
import { useFileSelection } from '../hooks/useFileSelection';
import { formatSearchContext } from '../hooks/useSearchModeContent';
import type { FileNode, ViewMode } from '../types';
import FolderContentGrid from './FolderContent/FolderContentGrid';
import FolderContentTable from './FolderContent/FolderContentTable';
import { VisibleThumbnails } from './visibleThumbnails';
import { FileThumbnail } from './FileThumbnail';
import { getThumbnailKind } from '../utils/fileTypeUtils';
import BoxSelectionOverlay from './FolderContent/BoxSelectionOverlay';
import './collectionFileView.css';

interface CollectionFileViewProps {
  groups: { label?: string; items: SearchFileResult[] }[];
  viewMode: ViewMode;
  onOpen: (item: SearchFileResult) => void;
  onOpenFolder: (item: SearchFileResult) => void;
  onDownload?: (item: SearchFileResult) => void;
  onDownloadSelection?: (items: SearchFileResult[]) => void;
  favoriteAction?: (item: SearchFileResult) => FavoriteAction | undefined;
  renderDetail?: (item: SearchFileResult) => ReactNode;
  onSelectionChange?: (items: SearchFileResult[]) => void;
}

export default function CollectionFileView({
  groups, viewMode, onOpen, onOpenFolder, onDownload, onDownloadSelection, favoriteAction, renderDetail, onSelectionChange,
}: CollectionFileViewProps) {
  const { t } = useTranslation();
  const isMobile = !Grid.useBreakpoint().lg;
  const containerRef = useRef<HTMLDivElement>(null);
  const itemsRef = useRef(new Map<string, HTMLElement>());
  const { selectedItems, setSelection, clearSelection, handleItemClick } = useFileSelection();
  const { selectionBox, wasRecentlySelecting } = useBoxSelection({
    enabled: !isMobile, containerRef, itemsRef, selectedItems, onSelectionChange: setSelection,
  });
  const openContextMenu = useContextMenuStore(state => state.openContextMenu);
  const { sections, records, nodes } = useMemo(() => {
    const records = new Map<string, { item: SearchFileResult; index: number }>();
    const nodes: FileNode[] = [];
    const sections = groups.map(({ label, items }) => ({
      label, entries: items.map(item => {
        const path = `${item.spaceId}::${item.path}`;
        records.set(path, { item, index: nodes.length });
        const node = { ...item, path };
        nodes.push(node);
        return node;
      }),
    }));
    return { sections, records, nodes };
  }, [groups]);
  const progressSource = useCallback((path: string) => records.get(path)?.item ?? null, [records]);
  const progressFor = useExplorerProgress(nodes, progressSource, itemsRef, viewMode);
  const selected = useMemo(() => [...selectedItems].flatMap(key => {
    const record = records.get(key);
    return record ? [record.item] : [];
  }), [records, selectedItems]);
  useEffect(() => {
    if (selected.length < selectedItems.size) {
      setSelection(new Set([...selectedItems].filter(key => records.has(key))));
    }
  }, [records, selected.length, selectedItems, setSelection]);
  // Parents can regroup the same records when their status bar updates.
  const lastReported = useRef<SearchFileResult[] | null>(null);
  useEffect(() => {
    if (!lastReported.current || selected.length !== lastReported.current.length ||
        selected.some((item, index) => item !== lastReported.current?.[index])) {
      lastReported.current = selected;
      onSelectionChange?.(selected);
    }
  }, [onSelectionChange, selected]);

  const [previews] = useState(() => new VisibleThumbnails());
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const held = useRef(false);
  const cancelTouch = () => clearTimeout(timer.current);
  useEffect(() => () => {
    clearTimeout(timer.current);
    useContextMenuStore.getState().closeContextMenu();
  }, []);
  function toggle(path: string, index: number) {
    const next = new Set(selectedItems);
    if (next.has(path)) next.delete(path);
    else next.add(path);
    setSelection(next, index);
  }

  function actions(item: SearchFileResult) {
    const entries = [
      { key: 'open', icon: <SelectOutlined />, label: t('browseMenu.open'), onClick: () => onOpen(item) },
      { key: 'location', icon: <FolderOpenOutlined />, label: t('recentHome.openFolder', { path: formatSearchContext(item) }), onClick: () => onOpenFolder(item) },
    ];
    if (onDownload && item.path.replaceAll('/', '')) entries.push({
      key: 'download', icon: <DownloadOutlined />, label: t(item.isDir ? 'browseMenu.folderDownloadZip' : 'browseMenu.download'),
      onClick: () => onDownload(item),
    });
    const favorite = favoriteAction?.(item);
    return favorite ? [...entries, favorite] : entries;
  }

  const bulkDownload = selected.length > 1 && selected.every(item => item.path.replaceAll('/', '')) && onDownloadSelection
    ? { key: 'download', icon: <DownloadOutlined />, label: t('browseMenu.download'), onClick: () => onDownloadSelection(selected) }
    : undefined;
  const selectionActions = selected.length === 1 ? actions(selected[0]) : bulkDownload ? [bulkDownload] : [];

  const common = {
    loading: false, selectedItems, itemsRef, dragOverFolder: null, progressFor,
    onItemClick: (event: MouseEvent<HTMLElement>, node: FileNode) => {
      const { item, index } = records.get(node.path)!;
      if (held.current) { held.current = false; return; }
      if (!isMobile || event.ctrlKey || event.metaKey || event.shiftKey) handleItemClick(event, node, index, nodes);
      else if (selected.length) toggle(node.path, index);
      else onOpen(item);
    },
    onItemDoubleClick: (path: string) => onOpen(records.get(path)!.item),
    onItemTouchStart: (node: FileNode) => {
      if (!isMobile) return;
      cancelTouch();
      held.current = false;
      timer.current = setTimeout(() => {
        held.current = true;
        toggle(node.path, records.get(node.path)!.index);
      }, 500);
    },
    onItemTouchEnd: cancelTouch, onItemTouchCancel: cancelTouch,
    onContextMenu: (event: MouseEvent<HTMLElement>, node: FileNode) => {
      event.preventDefault();
      if (isMobile) return;
      const { item, index } = records.get(node.path)!;
      if (selectedItems.has(node.path) && selected.length > 1 && bulkDownload) {
        openContextMenu(event.clientX, event.clientY, [bulkDownload]);
        return;
      }
      setSelection(new Set([node.path]), index);
      openContextMenu(event.clientX, event.clientY, actions(item));
    },
    renderActions: (node: FileNode) => {
      const menu: MenuProps = { items: actions(records.get(node.path)!.item), onClick: (e: Parameters<NonNullable<MenuProps['onClick']>>[0]) => e.domEvent.stopPropagation() };
      return <Dropdown menu={menu} trigger={['click']} placement="bottomRight">
        <Button type="text" size="small" className="collection-item-menu" icon={<MoreOutlined />}
          aria-label={t('browseMenu.itemActions', { name: node.name })} title={t('browseMenu.itemActions', { name: node.name })} data-item-action="true"
          onClick={e => e.stopPropagation()} onDoubleClick={e => e.stopPropagation()}
          onTouchStart={e => e.stopPropagation()} />
      </Dropdown>;
    },
    renderMeta: (node: FileNode) => {
      const { item } = records.get(node.path)!;
      const location = formatSearchContext(item);
      return <div className="collection-file-meta">
        <button type="button" title={location} className="collection-location"
          aria-label={t('recentHome.openFolder', { path: location })}
          onClick={event => { event.stopPropagation(); onOpenFolder(item); }}
          onTouchStart={event => event.stopPropagation()} onDoubleClick={event => event.stopPropagation()}>
          {location}
        </button>
        <small>{!item.isDir && formatSize(item.size)} {renderDetail?.(item)}</small>
      </div>;
    },
  };

  return <div className="collection-file-view" ref={containerRef}
    onClick={event => {
      if (!wasRecentlySelecting && !event.ctrlKey && !event.shiftKey && !event.metaKey &&
          !(event.target as HTMLElement).closest('[data-explorer-item],button,.ant-dropdown,.collection-selection')) clearSelection();
    }}
    onKeyDownCapture={event => {
      const target = event.target as HTMLElement;
      const path = target.dataset.explorerItem;
      if (event.key === 'Escape') clearSelection();
      else if (path && event.key === ' ') {
        event.preventDefault();
        event.stopPropagation();
        toggle(path, records.get(path)!.index);
      } else if (path && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
        event.preventDefault();
        setSelection(new Set(records.keys()));
      }
    }}>
    {sections.map(({ label, entries }, index) => entries.length > 0 && <section key={label ?? index} className="collection-file-group">
      {label && <h2>{label}</h2>}
      {viewMode === 'grid'
        ? <FolderContentGrid {...common} dataSource={entries} disableDraggable disableDrop thumbnailRegistry={previews}
          resolveThumbnail={key => records.get(key)?.item ?? null} />
        : <FolderContentTable {...common} dataSource={entries} disableDrag canWriteFiles={false}
          keyboardActivation showActions={false} renderIcon={node => {
            const { item } = records.get(node.path)!;
            const image = !item.isDir && getThumbnailKind(item.name);
            return image ? <FileThumbnail registry={previews} compact spaceId={item.spaceId} path={item.path}
              name={item.name} size={item.size} modified={item.modTime} image={image} /> : undefined;
          }} />}
    </section>)}
    {selectionBox && <BoxSelectionOverlay visible {...selectionBox} />}
    {selected.length > 0 && <div className="collection-selection">
      <span>{t('folderContent.selectedCount', { count: selected.length })}</span>
      {selectionActions.map(action =>
        <Button type="text" key={action.key} icon={action.icon} onClick={action.onClick}
          aria-label={action.label} title={action.label} />)}
      <Button type="text" icon={<CloseOutlined />} title={t('folderContent.clearSelection')}
        aria-label={t('folderContent.clearSelection')} onClick={clearSelection} />
    </div>}
  </div>;
}
