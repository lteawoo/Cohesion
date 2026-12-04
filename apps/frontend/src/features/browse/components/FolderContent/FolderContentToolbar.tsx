import React from 'react';
import { Space as AntSpace, Button } from 'antd';
import {
  UploadOutlined,
  LinkOutlined,
  ShareAltOutlined,
  LeftOutlined,
  RightOutlined,
} from '@ant-design/icons';
import { ExplorerViewSwitch } from '../ExplorerViewSwitch';
import type { ViewMode, SortConfig } from '../../types';
import FileSortSelect from './FileSortSelect';
import { useTranslation } from 'react-i18next';

interface FolderContentToolbarProps {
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
  onViewModeChange: (mode: ViewMode) => void;
  onSortChange: (config: SortConfig) => void;
}

const FolderContentToolbar: React.FC<FolderContentToolbarProps> = ({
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
  onViewModeChange,
  onSortChange,
}) => {
  const { t } = useTranslation();

  return (
    <div
      style={{
        display: 'flex',
        justifyContent: 'flex-start',
        alignItems: 'center',
        height: compact ? '100%' : undefined,
        overflowX: compact ? 'auto' : undefined,
        overflowY: compact ? 'hidden' : undefined,
        flexWrap: compact ? 'nowrap' : 'wrap',
        gap: compact ? '8px' : '8px 16px',
      }}
    >
      <AntSpace.Compact>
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
      </AntSpace.Compact>
      <div style={{ marginLeft: 'auto', minWidth: 0 }}>
        <AntSpace wrap={!compact}>
          {canUpload && (
            <Button
              icon={<UploadOutlined />}
              onClick={onUpload}
              aria-label={t('folderContentToolbar.upload')}
              title={t('folderContentToolbar.upload')}
            />
          )}
          {canUpload && onFileRequest && <Button icon={<LinkOutlined />} onClick={onFileRequest} title={t('fileRequest.manage')} aria-label={t('fileRequest.manage')} />}
          {onManageLinks && <Button icon={<ShareAltOutlined aria-hidden />} onClick={onManageLinks} title={t('downloadLink.manage')} aria-label={t('downloadLink.manage')} />}
          <FileSortSelect value={sortConfig} onChange={onSortChange} />
          <ExplorerViewSwitch viewMode={viewMode} onChange={onViewModeChange} />
        </AntSpace>
      </div>
    </div>
  );
};

export default FolderContentToolbar;
