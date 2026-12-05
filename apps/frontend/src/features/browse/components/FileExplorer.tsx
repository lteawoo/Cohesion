
import React from 'react';
import { theme } from 'antd';
import Favorites from '@/features/favorites/Favorites';
import FolderContent from './FolderContent';

const FileExplorer: React.FC<{ favorites?: boolean }> = ({ favorites }) => {
  const { token } = theme.useToken();

  return (
    <div className="file-explorer" style={{
      height: '100%',
      minHeight: 0,
      overflow: 'hidden',
      padding: '16px var(--file-explorer-padding-inline)',
      background: token.colorBgLayout
    }}>
      {favorites ? <Favorites /> : <FolderContent />}
    </div>
  );
};

export default FileExplorer;
