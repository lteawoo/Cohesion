import { StarFilled } from '@ant-design/icons';
import { App, Button, Grid, Spin, theme } from 'antd';
import { useMemo, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useAuth } from '@/features/auth/useAuth';
import { useBrowseStore } from '@/stores/browseStore';
import { useSpaceStore } from '@/stores/spaceStore';
import FilePreview from '@/features/browse/components/FilePreview/FilePreview';
import CollectionFileView from '@/features/browse/components/CollectionFileView';
import { ExplorerViewSwitch } from '@/features/browse/components/ExplorerViewSwitch';
import { useExplorerViewMode } from '@/features/browse/hooks/useExplorerViewMode';
import type { SearchFileResult } from '@/features/search/types';
import { useFavoriteSort } from './useFavoriteSort';
import { useExplorerPreview } from '@/features/browse/hooks/useExplorerPreview';
import { useFileOperations } from '@/features/browse/hooks/useFileOperations';
import { formatSearchContext } from '@/features/browse/hooks/useSearchModeContent';
import { useLibraryActivity } from '@/features/browse/hooks/useLibraryActivity';
import ExplorerStatusBar from '@/features/browse/components/FolderContent/ExplorerStatusBar';
import TransferPanel from '@/features/browse/components/FolderContent/TransferPanel';
import { favoriteKey, useFavorites } from './useFavorites';
import '@/features/browse/components/Home/recentFilesHome.css';
import './favorites.css';

export default function Favorites() {
  const { user } = useAuth();
  return user ? <AccountFavorites key={user.id} account={user.id} canRead={user.permissions.includes('file.read')} /> : null;
}

function AccountFavorites({ account, canRead }: { account: number; canRead: boolean }) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const { lg } = Grid.useBreakpoint();
  const navigate = useNavigate();
  const spaces = useSpaceStore(state => state.spaces);
  const setPath = useBrowseStore(state => state.setPath);
  const { items, ready, failed, reload, setFavorite } = useFavorites();
  const { handleFileDownload, handleCollectionDownload, cancelUpload, retryTransfer } = useFileOperations('');
  const activity = useLibraryActivity(undefined, async () => {});
  const [viewMode, setViewMode] = useExplorerViewMode();
  const [selection, setSelection] = useState<SearchFileResult[]>([]);
  const { sorted, control } = useFavoriteSort(items);
  const groups = useMemo(() => sorted.length ? [{ items: sorted }] : [], [sorted]);
  const viewport = useRef<HTMLDivElement>(null);
  const byKey = useMemo(() => new Map(sorted.map(item => [favoriteKey(item.spaceId, item.path), item])), [sorted]);
  const files = useMemo(() => Array.from(byKey, ([path, item]) => ({ ...item, path })), [byKey]);
  const viewer = useExplorerPreview('favorites:' + account, files, viewport);
  const opened = viewer.file && byKey.get(viewer.file.path);
  function openFolder(spaceId: number, path: string) {
    const space = spaces.find(space => space.id === spaceId);
    if (!space) return;
    setPath(path, space);
    void navigate('/', { replace: !!opened });
  }
  const css = { '--recent-ink': token.colorText, '--recent-muted': token.colorTextSecondary,
    '--recent-rule': token.colorBorderSecondary, '--recent-accent': token.colorText } as CSSProperties;
  return <div className="favorites-page" style={css}>
    <div className="recent-home">
      <div className="recent-home-scroll" ref={viewport} hidden={!!opened} tabIndex={-1}>
        <div className="recent-home-inner">
          <div className="recent-home-header">
            <h1>{t('favorites.title')}</h1>
            <div className="recent-home-controls">{control}<ExplorerViewSwitch viewMode={viewMode} onChange={setViewMode} /></div>
          </div>
          {failed && <p className="recent-home-message" role="status">{t('favorites.loadFailed')}
            <Button size="small" onClick={reload}>{t('folderContent.retry')}</Button></p>}
          {!ready && !failed && canRead && <div className="recent-home-message" role="status"><Spin size="small" /></div>}
          {(!canRead || ready) && !items.length && <p className="recent-home-message">{t('favorites.empty')}</p>}
          <CollectionFileView groups={groups} viewMode={viewMode} onSelectionChange={setSelection}
            onOpen={item => item.isDir ? openFolder(item.spaceId, item.path) : viewer.open(favoriteKey(item.spaceId, item.path))}
            onOpenFolder={item => openFolder(item.spaceId, item.parentPath)}
            onDownloadSelection={handleCollectionDownload}
            onDownload={item => void handleFileDownload(item.spaceId, item)}
            favoriteAction={item => ({ key: 'favorite', icon: <StarFilled />, label: t('favorites.remove'),
              onClick: () => void setFavorite(item.spaceId, item.path, false).catch(() => message.error(t('favorites.updateFailed'))) })} />
        </div>
      </div>
    </div>
    {opened && <FilePreview file={opened} spaceId={opened.spaceId} previous={viewer.previous} next={viewer.next}
      onNavigate={viewer.open} onClose={viewer.close} onDownload={() => void handleFileDownload(opened.spaceId, opened)}
      location={{ label: formatSearchContext(opened), onOpenFolder: () => openFolder(opened.spaceId, opened.parentPath) }} />}
    <ExplorerStatusBar path="" selection={selection.filter(item => byKey.has(favoriteKey(item.spaceId, item.path)))} onNavigate={() => {}}>
      <TransferPanel isMobile={!lg} onCancelUpload={cancelUpload} onRetryTransfer={retryTransfer}
        activity={activity.report} activityUnavailable={activity.unavailable} activityLoading={activity.loading} />
    </ExplorerStatusBar>
  </div>;
}
