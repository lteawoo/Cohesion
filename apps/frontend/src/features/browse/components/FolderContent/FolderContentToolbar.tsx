import React from 'react';
import { Button, Dropdown, Space, Tag } from 'antd';
import type { MenuProps } from 'antd';
import {
  UploadOutlined,
  FolderAddOutlined,
  LinkOutlined,
  MoreOutlined,
  ShareAltOutlined,
  LeftOutlined,
  RightOutlined,
} from '@ant-design/icons';
import { ExplorerViewSwitch } from '../ExplorerViewSwitch';
import type { ViewMode, SortConfig } from '../../types';
import FileSortSelect from './FileSortSelect';
import { useTranslation } from 'react-i18next';
import './folderContentToolbar.css';

interface FolderToolbarLocationProps {
  name: string;
  parentPath: string;
  readOnlyLabel?: string;
}

interface FolderContentToolbarProps {
  searchControls?: React.ReactNode;
  location: FolderToolbarLocationProps;
  viewMode: ViewMode;
  sortConfig: SortConfig;
  canUpload: boolean;
  canGoBack?: boolean;
  canGoForward?: boolean;
  compact?: boolean;
  onGoBack?: () => void;
  onGoForward?: () => void;
  onUpload: () => void;
  onManageLinks?: () => void;
  onFileRequest?: () => void;
  onCreateFolder?: () => void;
  onViewModeChange: (mode: ViewMode) => void;
  onSortChange: (config: SortConfig) => void;
}

export function FolderToolbarLocation({ name, parentPath, readOnlyLabel }: FolderToolbarLocationProps) {
  return (
    <div className="folder-toolbar-location">
      {parentPath && <bdi className="folder-toolbar-parent" title={parentPath}>{parentPath}</bdi>}
      <div className="folder-toolbar-title">
        <h1 title={name}><bdi>{name}</bdi></h1>
        {readOnlyLabel && <Tag>{readOnlyLabel}</Tag>}
      </div>
    </div>
  );
}

const FolderContentToolbar: React.FC<FolderContentToolbarProps> = ({
  searchControls,
  location,
  viewMode,
  sortConfig,
  canUpload,
  canGoBack = false,
  canGoForward = false,
  compact = false,
  onGoBack,
  onGoForward,
  onUpload,
  onManageLinks,
  onFileRequest,
  onCreateFolder,
  onViewModeChange,
  onSortChange,
}) => {
  const { t } = useTranslation();
  const moreItems: NonNullable<MenuProps['items']> = [];
  if (canUpload && onCreateFolder) {
    moreItems.push({ key: 'create-folder', icon: <FolderAddOutlined aria-hidden />, label: t('browseMenu.createFolder'), onClick: onCreateFolder });
  }
  if (canUpload && onFileRequest) {
    moreItems.push({ key: 'file-request', icon: <LinkOutlined aria-hidden />, label: t('fileRequest.manage'), onClick: onFileRequest });
  }
  if (onManageLinks) {
    moreItems.push({ key: 'download-links', icon: <ShareAltOutlined aria-hidden />, label: t('downloadLink.manage'), onClick: onManageLinks });
  }
  const moreMenu = { items: moreItems, 'data-selection-exclude': 'true' };

  return (
    <div className={compact ? 'folder-toolbar folder-toolbar-compact' : 'folder-toolbar'}>
      <Space.Compact className="folder-toolbar-history">
        <Button
          icon={<LeftOutlined />}
          onClick={onGoBack}
          disabled={!canGoBack}
          aria-label={t('folderContentToolbar.prevFolder')}
          title={t('folderContentToolbar.prevFolder')}
        />
        <Button
          icon={<RightOutlined />}
          onClick={onGoForward}
          disabled={!canGoForward}
          aria-label={t('folderContentToolbar.nextFolder')}
          title={t('folderContentToolbar.nextFolder')}
        />
      </Space.Compact>
      <FolderToolbarLocation {...location} />
      <div className="folder-toolbar-controls">
        {searchControls ?? <FileSortSelect value={sortConfig} onChange={onSortChange} />}
        <ExplorerViewSwitch viewMode={viewMode} onChange={onViewModeChange} />
        {moreItems.length > 0 && (
          <Dropdown menu={moreMenu} trigger={['click']} placement="bottomRight" autoFocus>
            <Button icon={<MoreOutlined />} aria-haspopup="menu" title={t('browseMenu.folderActions')} aria-label={t('browseMenu.folderActions')} />
          </Dropdown>
        )}
      </div>
      {canUpload && (
        <Button className="folder-toolbar-upload" type="primary" icon={<UploadOutlined aria-hidden />} onClick={onUpload}>
          {t('folderContentToolbar.upload')}
        </Button>
      )}
    </div>
  );
};

export default FolderContentToolbar;
