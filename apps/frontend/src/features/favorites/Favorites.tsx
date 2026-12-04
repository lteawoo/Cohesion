import { FolderOutlined, StarFilled } from '@ant-design/icons';
import { App, Button, Grid, Spin, Tooltip, theme } from 'antd';
import { useMemo, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useAuth } from '@/features/auth/useAuth';
import { useBrowseStore } from '@/stores/browseStore';
import { useSpaceStore } from '@/stores/spaceStore';
import FilePreview from '@/features/browse/components/FilePreview/FilePreview';
import { FileTypeIcon } from '@/features/browse/components/FileTypeIcon';
import { FileThumbnail } from '@/features/browse/components/FileThumbnail';
import { VisibleThumbnails } from '@/features/browse/components/visibleThumbnails';
import { getThumbnailKind } from '@/features/browse/utils/fileTypeUtils';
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
  const { handleFileDownload, cancelUpload, retryTransfer } = useFileOperations('');
  const activity = useLibraryActivity(undefined, async () => {});
  const [registry] = useState(() => new VisibleThumbnails());
  const viewport = useRef<HTMLDivElement>(null);
  const byKey = useMemo(() => new Map(items.map(item => [favoriteKey(item.spaceId, item.path), item])), [items]);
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
    '--recent-row-rule': token.colorFillSecondary, '--recent-accent': token.colorText } as CSSProperties;
  return <div className="favorites-page" style={css}>
    <div className="recent-home">
      <div className="recent-home-scroll" ref={viewport} hidden={!!opened} tabIndex={-1}>
        <div className="recent-home-inner">
          <h1>{t('favorites.title')}</h1>
          {failed && <p className="recent-home-message" role="status">{t('favorites.loadFailed')}
            <Button size="small" onClick={reload}>{t('folderContent.retry')}</Button></p>}
          {!ready && !failed && canRead && <div className="recent-home-message" role="status"><Spin size="small" /></div>}
          {(!canRead || ready) && !items.length && <p className="recent-home-message">{t('favorites.empty')}</p>}
          <div className="recent-home-group"><ul>{items.map(item => {
            const key = favoriteKey(item.spaceId, item.path);
            const image = !item.isDir && getThumbnailKind(item.name);
            const context = formatSearchContext(item);
            return <li key={key}>
              <button className="recent-home-open" type="button" data-explorer-item={key} aria-label={item.name}
                onClick={() => item.isDir ? openFolder(item.spaceId, item.path) : viewer.open(key)}>
                <span className="recent-home-art" aria-hidden="true">{item.isDir ? <FolderOutlined style={{ fontSize: 24 }} /> : image ?
                  <FileThumbnail compact registry={registry} spaceId={item.spaceId} path={item.path}
                    name={item.name} modified={item.modTime} size={item.size} image={image} /> :
                  <FileTypeIcon filename={item.name} size={24} />}</span>
                <bdi className="recent-home-name">{item.name}</bdi>
              </button>
              <button className="recent-home-path" type="button" title={context}
                aria-label={t('recentHome.openFolder', {path: context})}
                onClick={() => openFolder(item.spaceId, item.parentPath)}><bdi>{context}</bdi></button>
              <Tooltip title={t('favorites.remove')}><Button className="favorite-remove" type="text"
                icon={<StarFilled />} aria-label={t('favorites.removeItem', {name: item.name})}
                onClick={() => void setFavorite(item.spaceId, item.path, false).catch(() => message.error(t('favorites.updateFailed')))} /></Tooltip>
            </li>;
          })}</ul></div>
        </div>
      </div>
    </div>
    {opened && <FilePreview file={opened} spaceId={opened.spaceId} previous={viewer.previous} next={viewer.next}
      onNavigate={viewer.open} onClose={viewer.close} onDownload={() => void handleFileDownload(opened.spaceId, opened)}
      location={{ label: formatSearchContext(opened), onOpenFolder: () => openFolder(opened.spaceId, opened.parentPath) }} />}
    <ExplorerStatusBar path="" selection={[]} onNavigate={() => {}}>
      <TransferPanel isMobile={!lg} onCancelUpload={cancelUpload} onRetryTransfer={retryTransfer}
        activity={activity.report} activityUnavailable={activity.unavailable} activityLoading={activity.loading} />
    </ExplorerStatusBar>
  </div>;
}
