import type { MenuProps } from 'antd';
import {
  FileSearchOutlined,
  FolderOpenOutlined,
  DownloadOutlined,
  ShareAltOutlined,
  DeleteOutlined,
  EditOutlined,
  CopyOutlined,
  ScissorOutlined,
  FolderOutlined,
} from '@ant-design/icons';
import type { FileNode } from './types';

type TranslationOptions = Record<string, unknown>;
type TranslateFn = (key: string, options?: TranslationOptions) => string;

// Utility functions
export const formatSize = (bytes: number): string => {
  if (bytes === 0) return '0 B';
  const k = 1024;
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.floor(Math.log(bytes) / Math.log(k));
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i];
};

export const formatDate = (dateString: string): string => {
  if (!dateString) return '-';
  const date = new Date(dateString);
  return date.toLocaleString();
};

// Context menu builders
export interface FavoriteAction {
  key: 'favorite';
  icon: React.ReactNode;
  label: string;
  onClick: () => void;
}

export interface ContextMenuCallbacks {
  onExclude?: (path: string) => void;
  favoriteAction?: (record: FileNode) => FavoriteAction | undefined;
  onOpen: (record: FileNode) => void;
  onShare?: (path: string) => void;
  onDownload: (path: string) => void;
  onCopy: (sources: string[]) => void;
  onMove: (sources: string[]) => void;
  onRename: (record: FileNode) => void;
  onDelete: (record: FileNode) => void;
  onBulkShare?: () => void;
  onBulkDownload: () => void;
  onBulkDelete: () => void;
  onCreateFolder: () => void;
}

export function buildSingleItemMenu(
  record: FileNode,
  callbacks: ContextMenuCallbacks,
  t: TranslateFn,
  options?: { canWriteFiles?: boolean }
): MenuProps['items'] {
  const canWriteFiles = options?.canWriteFiles ?? true;
  const favorite = callbacks.favoriteAction?.(record);
  return [
    {
      key: 'open',
      icon: <FolderOpenOutlined />,
      label: t('browseMenu.open'),
      onClick: () => callbacks.onOpen(record),
    },
    {
      key: 'download',
      icon: <DownloadOutlined />,
      label: record.isDir ? t('browseMenu.folderDownloadZip') : t('browseMenu.download'),
      onClick: () => callbacks.onDownload(record.path),
    },
    ...(favorite ? [favorite] : []),
    ...(record.isDir && callbacks.onExclude ? [{
      key: 'exclude', icon: <FileSearchOutlined />, label: t('indexing.exclude'),
      onClick: () => callbacks.onExclude?.(record.path),
    }] : []),
    ...(!record.isDir && callbacks.onShare ? [{
      key: 'share',
      icon: <ShareAltOutlined aria-hidden />,
      label: t('downloadLink.create'),
      onClick: () => callbacks.onShare?.(record.path),
    }] : []),
    ...(canWriteFiles
      ? [
          {
            key: 'copy',
            icon: <CopyOutlined />,
            label: t('browseMenu.copy'),
            onClick: () => callbacks.onCopy([record.path]),
          },
          {
            key: 'move',
            icon: <ScissorOutlined />,
            label: t('browseMenu.move'),
            onClick: () => callbacks.onMove([record.path]),
          },
          {
            key: 'rename',
            icon: <EditOutlined />,
            label: t('browseMenu.rename'),
            onClick: () => callbacks.onRename(record),
          },
          { type: 'divider' as const },
          {
            key: 'delete',
            icon: <DeleteOutlined />,
            label: t('browseMenu.moveToTrash'),
            danger: true,
            onClick: () => callbacks.onDelete(record),
          },
        ]
      : []),
  ];
}

export function buildMultiItemMenu(
  sources: string[],
  callbacks: Pick<ContextMenuCallbacks, 'onBulkShare' | 'onBulkDownload' | 'onCopy' | 'onMove' | 'onBulkDelete'>,
  t: TranslateFn,
  options?: { canWriteFiles?: boolean }
): MenuProps['items'] {
  const canWriteFiles = options?.canWriteFiles ?? true;
  return [
    {
      key: 'selection-summary',
      label: t('browseMenu.selectedCount', { count: sources.length }),
      disabled: true,
    },
    { type: 'divider' as const },
    {
      key: 'download',
      icon: <DownloadOutlined />,
      label: t('browseMenu.download'),
      onClick: callbacks.onBulkDownload,
    },
    ...(callbacks.onBulkShare ? [{
      key: 'share',
      icon: <ShareAltOutlined />,
      label: t('downloadLink.create'),
      onClick: callbacks.onBulkShare,
    }] : []),
    ...(canWriteFiles
      ? [
          {
            key: 'copy',
            icon: <CopyOutlined />,
            label: t('browseMenu.copy'),
            onClick: () => callbacks.onCopy(sources),
          },
          {
            key: 'move',
            icon: <ScissorOutlined />,
            label: t('browseMenu.move'),
            onClick: () => callbacks.onMove(sources),
          },
          { type: 'divider' as const },
          {
            key: 'delete',
            icon: <DeleteOutlined />,
            label: t('browseMenu.moveToTrash'),
            danger: true,
            onClick: callbacks.onBulkDelete,
          },
        ]
      : []),
  ];
}

export function buildEmptyAreaMenu(
  onCreateFolder: () => void,
  t: TranslateFn,
  options?: { canWriteFiles?: boolean }
): MenuProps['items'] {
  const canWriteFiles = options?.canWriteFiles ?? true;
  if (!canWriteFiles) {
    return [];
  }
  return [
    {
      key: 'create-folder',
      icon: <FolderOutlined />,
      label: t('browseMenu.createFolder'),
      onClick: onCreateFolder,
    },
  ];
}

// Sort options
export function buildSortOptions(t: TranslateFn) {
  return [
    { value: 'name-ascend', label: t('browseMenu.sortNameAsc') },
    { value: 'name-descend', label: t('browseMenu.sortNameDesc') },
    { value: 'modTime-ascend', label: t('browseMenu.sortModTimeAsc') },
    { value: 'modTime-descend', label: t('browseMenu.sortModTimeDesc') },
    { value: 'size-ascend', label: t('browseMenu.sortSizeAsc') },
    { value: 'size-descend', label: t('browseMenu.sortSizeDesc') },
  ];
}
