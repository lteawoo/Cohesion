import type { FavoriteAction } from '../../constants';
import React from 'react';
import { MdDriveFileMove } from 'react-icons/md';
import { Table, Dropdown, Button } from 'antd';
import type { MenuProps } from 'antd';
import { FolderFilled, MoreOutlined, EditOutlined, DeleteOutlined, CopyOutlined, DownloadOutlined, ShareAltOutlined } from '@ant-design/icons';
import type { FileNode } from '../../types';
import type { WindowPosition } from '../../hooks/useExplorerWindow';
import type { FileProgress } from '../../hooks/useFileProgress';
import { FileProgressIndicator } from './FileProgressIndicator';
import { formatDate, formatSize } from '../../constants';
import { FileTypeIcon } from '../FileTypeIcon';
import { useTranslation } from 'react-i18next';

interface FolderContentTableProps {
  dataSource: FileNode[];
  position?: WindowPosition;
  progressFor?: (row: FileNode) => FileProgress | undefined;
  loading: boolean;
  selectedItems: Set<string>;
  dragOverFolder: string | null;
  onItemClick: (e: React.MouseEvent<HTMLElement>, record: FileNode, index: number) => void;
  onItemDoubleClick: (path: string) => void;
  onItemTouchStart?: (record: FileNode, index: number) => void;
  onItemTouchEnd?: () => void;
  onItemTouchCancel?: () => void;
  onContextMenu: (e: React.MouseEvent<HTMLElement>, record: FileNode) => void;
  onItemDragStart?: (e: React.DragEvent<HTMLElement>, record: FileNode) => void;
  onItemDragEnd?: (e: React.DragEvent<HTMLElement>) => void;
  onFolderDragOver?: (e: React.DragEvent<HTMLElement>, record: FileNode) => void;
  onFolderDragLeave?: (e: React.DragEvent<HTMLElement>) => void;
  onFolderDrop?: (e: React.DragEvent<HTMLElement>, record: FileNode) => void;
  disableDrag?: boolean;
  canWriteFiles: boolean;
  favoriteAction?: (record: FileNode) => FavoriteAction | undefined;
  onItemShare?: (path: string) => void;
  onItemDownload?: (record: FileNode) => void;
  onItemCopy?: (record: FileNode) => void;
  onItemMove?: (record: FileNode) => void;
  onItemRename?: (record: FileNode) => void;
  onItemDelete?: (record: FileNode) => void;
  showActions?: boolean;
  keyboardActivation?: boolean;
  itemsRef?: React.MutableRefObject<Map<string, HTMLElement>>;
  rowKeyResolver?: (record: FileNode) => string;
  renderName?: (record: FileNode) => React.ReactNode;
  renderIcon?: (record: FileNode) => React.ReactNode;
  renderActions?: (record: FileNode) => React.ReactNode;
  renderMeta?: (record: FileNode) => React.ReactNode;
  emptyText?: React.ReactNode;
}

const FolderContentTable: React.FC<FolderContentTableProps> = ({
  dataSource,
  position,
  progressFor,
  loading,
  selectedItems,
  dragOverFolder,
  onItemClick,
  onItemDoubleClick,
  onItemTouchStart,
  onItemTouchEnd,
  onItemTouchCancel,
  onContextMenu,
  onItemDragStart,
  onItemDragEnd,
  onFolderDragOver,
  onFolderDragLeave,
  onFolderDrop,
  disableDrag = false,
  canWriteFiles,
  favoriteAction,
  onItemShare,
  onItemDownload,
  onItemCopy,
  onItemMove,
  onItemRename,
  onItemDelete,
  showActions = true,
  keyboardActivation = false,
  rowKeyResolver,
  itemsRef,
  renderName,
  renderMeta,
  renderActions,
  renderIcon,
  emptyText,
}) => {
  const { t } = useTranslation();
  const resolvedEmptyText = emptyText ?? t('folderContent.folderEmpty');
  const columns = [
    {
      key: 'entry',
      dataIndex: 'name',
      width: '100%',
      render: (_: string, record: FileNode) => {
        const progress = progressFor?.(record);
        const favorite = favoriteAction?.(record);
        const menuItems: MenuProps['items'] = [
          {
            key: 'download',
            icon: <DownloadOutlined />,
            label: record.isDir ? t('browseMenu.folderDownloadZip') : t('browseMenu.download'),
          },
          ...(!record.isDir && onItemShare ? [{ key: 'share', icon: <ShareAltOutlined aria-hidden />, label: t('downloadLink.create') }] : []),
          ...(canWriteFiles
            ? [
                {
                  key: 'copy',
                  icon: <CopyOutlined />,
                  label: t('browseMenu.copy'),
                },
                {
                  key: 'move',
                  icon: <MdDriveFileMove aria-hidden size={18} />,
                  label: t('browseMenu.move'),
                },
                {
                  key: 'rename',
                  icon: <EditOutlined />,
                  label: t('browseMenu.rename'),
                },
                { type: 'divider' as const },
                {
                  key: 'delete',
                  icon: <DeleteOutlined />,
                  label: t('browseMenu.moveToTrash'),
                  danger: true,
                },
              ]
            : []),
        ];

        return (
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, width: '100%' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flex: 1 }}>
              {renderIcon?.(record) ?? (record.isDir ? (
                <FolderFilled style={{ color: 'var(--app-folder-icon-color, #415a77)', fontSize: 18 }} />
              ) : (
                <FileTypeIcon filename={record.name} size={18} />
              ))}
              <div style={{ minWidth: 0, flex: 1 }}>
                <div title={record.name} style={{ fontWeight: 500, color: 'inherit', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                  {renderName ? renderName(record) : record.name}
                </div>
                <div style={{ fontSize: 12, opacity: 0.72 }} className={progress ? 'file-progress-metadata' : undefined}>
                  <div>{renderMeta
                    ? renderMeta(record)
                    : `${record.isDir ? '-' : formatSize(record.size)} | ${formatDate(record.modTime)}`}</div>
                  {progress && <FileProgressIndicator progress={progress} />}
                </div>
              </div>
            </div>
            {renderActions?.(record)}
            {(showActions || favorite) && (
              <Dropdown
                trigger={['click']}
                placement="bottomRight"
                menu={{
                  items: [...(showActions ? menuItems : []), ...(favorite ? [favorite] : [])],
                  onClick: (info: Parameters<NonNullable<MenuProps['onClick']>>[0]) => {
                    const { key, domEvent } = info;
                    domEvent.stopPropagation();
                    if (key === 'share') onItemShare?.(record.path);
                    if (key === 'download') onItemDownload?.(record);
                    if (key === 'copy') onItemCopy?.(record);
                    if (key === 'move') onItemMove?.(record);
                    if (key === 'rename') onItemRename?.(record);
                    if (key === 'delete') onItemDelete?.(record);
                  },
                }}
              >
                <Button
                  type="text"
                  size="small"
                  icon={<MoreOutlined />}
                  data-item-action="true"
                  onClick={(e) => e.stopPropagation()}
                  onDoubleClick={(e) => e.stopPropagation()}
                  aria-label={t('browseMenu.itemActions', { name: record.name })}
                  title={t('browseMenu.itemActions', { name: record.name })}
                />
              </Dropdown>
            )}
          </div>
        );
      },
    },
  ];

  return (
    <Table<FileNode>
      dataSource={dataSource}
      columns={columns}
      tableLayout="fixed"
      loading={loading}
      rowKey={rowKeyResolver ?? 'path'}
      pagination={false}
      showHeader={false}
      rowClassName={(record: FileNode) => {
        if (dragOverFolder === record.path) {
          return 'folder-content-row folder-content-row-dragover';
        }
        if (selectedItems.has(record.path)) {
          return 'folder-content-row folder-content-row-selected';
        }
        return 'folder-content-row';
      }}
      onRow={(record: FileNode, local = 0) => {
        const pinnedIndex = local === dataSource.length - 1 ? position?.pinned : undefined;
        const index = pinnedIndex ?? (position?.start ?? 0) + local;
        return {
          style: pinnedIndex !== undefined ? { position: 'absolute', left: -10000 } : undefined,
          'aria-rowindex': position ? index + 1 : undefined,
          ref: itemsRef ? (element: HTMLTableRowElement | null) => {
            if (element) itemsRef.current.set(record.path, element);
            else itemsRef.current.delete(record.path);
          } : undefined,
          'data-explorer-item': record.path,
          tabIndex: keyboardActivation ? 0 : undefined,
          onKeyDown: keyboardActivation ? (event: React.KeyboardEvent<HTMLTableRowElement>) => {
            if (event.key === ' ' && event.target === event.currentTarget) {
              event.preventDefault();
              event.currentTarget.click();
            } else if (event.key === 'Enter' && event.target === event.currentTarget) {
              event.preventDefault();
              onItemDoubleClick(record.path);
            }
          } : undefined,
          onClick: (e: React.MouseEvent<HTMLElement>) => onItemClick(e, record, index),
          onDoubleClick: () => onItemDoubleClick(record.path),
          onTouchStart: () => onItemTouchStart?.(record, index),
          onTouchMove: () => onItemTouchCancel?.(),
          onTouchEnd: () => onItemTouchEnd?.(),
          onTouchCancel: () => onItemTouchCancel?.(),
          onContextMenu: (e: React.MouseEvent<HTMLElement>) => onContextMenu(e, record),
          draggable: !disableDrag,
          onDragStart: disableDrag ? undefined : (e: React.DragEvent<HTMLElement>) => onItemDragStart?.(e, record),
          onDragEnd: disableDrag ? undefined : (e: React.DragEvent<HTMLElement>) => onItemDragEnd?.(e),
          onDragOver: disableDrag ? undefined : (e: React.DragEvent<HTMLElement>) => record.isDir && onFolderDragOver?.(e, record),
          onDragLeave: disableDrag ? undefined : (e: React.DragEvent<HTMLElement>) => record.isDir && onFolderDragLeave?.(e),
          onDrop: disableDrag ? undefined : (e: React.DragEvent<HTMLElement>) => record.isDir && onFolderDrop?.(e, record),
        };
      }}
      locale={{ emptyText: resolvedEmptyText }}
    />
  );
};

export default FolderContentTable;
