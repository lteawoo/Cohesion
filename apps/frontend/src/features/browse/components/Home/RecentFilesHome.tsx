import { Button, Dropdown, Spin, theme } from 'antd';
import { useMemo, useRef, useState, type ReactNode, type CSSProperties } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router';
import { useAuth } from '@/features/auth/useAuth';
import type { AuthUser } from '@/api/auth';
import { useSpaceStore } from '@/stores/spaceStore';
import { useBrowseStore } from '@/stores/browseStore';
import SpaceCreationFlow from '@/features/space/components/SpaceCreationFlow';
import type { FileNode } from '../../types';
import { useExplorerPreview } from '../../hooks/useExplorerPreview';
import { formatSearchContext } from '../../hooks/useSearchModeContent';
import ExplorerStatusBar from '../FolderContent/ExplorerStatusBar';
import { FileThumbnail } from '../FileThumbnail';
import { VisibleThumbnails } from '../visibleThumbnails';
import { FileProgressIndicator } from '../FolderContent/FileProgressIndicator';
import CollectionFileView from '../CollectionFileView';
import { ExplorerViewSwitch } from '../ExplorerViewSwitch';
import { useExplorerViewMode } from '../../hooks/useExplorerViewMode';
import type { SearchFileResult } from '@/features/search/types';
import type { FavoriteAction } from '../../constants';
import FilePreview from '../FilePreview/FilePreview';
import { useRecentFiles, type RecentFile, type RecentKind } from './useRecentFiles';
import './recentFilesHome.css';

type Props = {
  revisions: string;
  tasks?: ReactNode;
  favoriteAction?: (item: SearchFileResult) => FavoriteAction | undefined;
  onDownloadSelection?: (items: SearchFileResult[]) => void;
  onDownload: (spaceId: number, file: FileNode) => Promise<void>;
};

const kinds: RecentKind[] = ['added', 'opened'];
const rowKey = (file: SearchFileResult) => file.spaceId + '::' + file.path;

export default function RecentFilesHome(props: Props) {
  const { user } = useAuth();
  return user ? <AccountHome key={user.id} user={user} {...props} /> : null;
}

function AccountHome({ user, revisions, onDownload, onDownloadSelection, tasks, favoriteAction }: Props & { user: AuthUser }) {
  const { t, i18n } = useTranslation();
  const [previews] = useState(() => new VisibleThumbnails());
  const { token } = theme.useToken();
  const navigate = useNavigate();
  const location = useLocation();
  const spaces = useSpaceStore(state => state.spaces);
  const spacesLoading = useSpaceStore(state => state.isLoading);
  const setPath = useBrowseStore(state => state.setPath);
  const preference = 'cohesion.home.tab.' + user.id;
  const [kind, setKind] = useState<RecentKind>(() => {
    try { return localStorage.getItem(preference) === 'opened' ? 'opened' : 'added'; }
    catch { return 'added'; }
  });
  const [selection, setSelection] = useState<SearchFileResult[]>([]);
  const [setup, setSetup] = useState(false);
  const [viewMode, setViewMode] = useExplorerViewMode();
  const viewport = useRef<HTMLDivElement>(null);
  const canRead = user.permissions.includes('file.read');
  const { result, reload } = useRecentFiles(kind, canRead, revisions);
  const items = useMemo(() => new Map(result?.files.filter(file => spaces.some(space => space.id === file.spaceId))
    .map(file => [rowKey(file), file])), [result, spaces]);
  const scope = JSON.stringify(['home', user.id, kind]);
  const previewPath: string | undefined = location.state?.viewer?.scope === scope ? location.state.viewer.path : undefined;
  const continuing = useRecentFiles('continue', canRead, revisions, !!previewPath);
  const resumeItems = useMemo(() => new Map(continuing.result?.files.filter(file => spaces.some(space => space.id === file.spaceId))
    .map(file => ['continue:' + rowKey(file), file])), [continuing.result, spaces]);
  const previewItems = useMemo(() => {
    if (previewPath) return previewPath.startsWith('continue:') ? resumeItems : items;
    return new Map([...items, ...resumeItems]);
  }, [previewPath, items, resumeItems]);
  const targets = useMemo(() => Array.from(previewItems, ([path, file]) => ({ ...file, path })), [previewItems]);
  const viewer = useExplorerPreview(scope, targets, viewport);
  const opened = viewer.file && previewItems.get(viewer.file.path);
  const openFolder = (id: number, parent: string) => {
    const space = spaces.find(item => item.id === id);
    if (!space) return;
    if (opened) {
      const state = { ...location.state };
      delete state.viewer;
      void navigate('/', { replace: true, state });
    }
    setPath(parent, space);
  };
  const changeKind = (tab: RecentKind) => {
    if (kind === tab) return;
    setSelection([]);
    setKind(tab);
    if (viewport.current) viewport.current.scrollTop = 0;
    try { localStorage.setItem(preference, tab); } catch { /* Browsing works without storage. */ }
  };
  const locale = i18n.resolvedLanguage || i18n.language;
  const formatters = useMemo(() => ({
    date: new Intl.DateTimeFormat(locale, { year: 'numeric', month: 'short', day: 'numeric' }),
    time: new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }),
  }), [locale]);
  const today = new Date().toDateString();
  const groups = useMemo(() => {
    const yesterday = new Date(today);
    yesterday.setDate(yesterday.getDate() - 1);
    const groupsByDay = new Map<string, RecentFile[]>();
    for (const item of items.values()) {
      const day = new Date(item.eventTime).toDateString();
      const group = groupsByDay.get(day);
      if (group) group.push(item); else groupsByDay.set(day, [item]);
    }
    return Array.from(groupsByDay, ([day, files]) => ({
      label: day === today ? t('recentHome.today') : day === yesterday.toDateString()
        ? t('recentHome.yesterday') : formatters.date.format(new Date(day)),
      items: files,
    }));
  }, [items, today, formatters, t]);
  const css = { '--recent-ink': token.colorText, '--recent-muted': token.colorTextSecondary,
    '--recent-rule': token.colorBorderSecondary,
    '--recent-accent': token.colorText } as CSSProperties;

  return <>
    <div className="recent-home" style={css}>
      <div className="recent-home-scroll" ref={viewport} tabIndex={-1} hidden={!!opened}>
        <div className="recent-home-inner">
          {resumeItems.size > 0 && <section className="continue-home" aria-labelledby="continue-title">
            <h2 id="continue-title">{t('recentHome.continue')}</h2>
            <div className="continue-files">{Array.from(resumeItems, ([key, file]) => (
              <button key={key} type="button" data-explorer-item={key} onClick={() => viewer.open(key)}>
                <span aria-hidden="true" className="continue-cover">
                  <FileThumbnail name={file.name} compact registry={previews} image={file.kind === 'video' ? 'poster' : 'cover'}
                    spaceId={file.spaceId} path={file.path} modified={file.modTime} size={file.size} />
                  <FileProgressIndicator album progress={file} />
                </span>
                <span className="continue-file-info">
                  <strong title={file.name}>{file.name}</strong>
                  <span title={formatSearchContext(file)}>{formatSearchContext(file)}</span>
                  <FileProgressIndicator progress={file} />
                </span>
              </button>
            ))}</div>
          </section>}
          {continuing.result?.failed && <div className="continue-error">
            {t('recentHome.continueFailed')} <Button size="small" onClick={continuing.reload}>{t('folderContent.retry')}</Button>
          </div>}
          <div className="recent-home-header">
            <div className="recent-home-tabs" role="tablist" aria-label={t('recentHome.title')}>
              {kinds.map((tab, index) => <button type="button" role="tab" key={tab} id={'tab-' + tab}
                tabIndex={kind === tab ? 0 : -1} aria-selected={kind === tab} aria-controls="recent-files-panel"
                onClick={() => changeKind(tab)} onKeyDown={event => {
                  const next = event.key === 'Home' ? 0 : event.key === 'End' ? 1 :
                    ['ArrowLeft', 'ArrowRight'].includes(event.key) ? 1 - index : -1;
                  if (next < 0) return;
                  event.preventDefault();
                  changeKind(kinds[next]);
                  document.getElementById('tab-' + kinds[next])?.focus();
                }}>{t('recentHome.' + tab)}</button>)}
            </div>
            <ExplorerViewSwitch viewMode={viewMode} onChange={setViewMode} />
          </div>
          <div role="tabpanel" id="recent-files-panel" aria-labelledby={'tab-' + kind}>
            {result?.failed && <div className="recent-home-message" role="status">{t('recentHome.failed')}
              <Button size="small" onClick={reload}>{t('folderContent.retry')}</Button></div>}
            {canRead && !result ? <div className="recent-home-message" role="status"><Spin size="small" /></div>
              : !items.size && result?.failed ? null
              : !items.size ? <div className="recent-home-message">
                <p>{t(kind === 'opened' ? 'recentHome.emptyOpened' : 'recentHome.emptyAdded')}</p>
                {kind === 'added' && !spacesLoading && (spaces.length ? (
                  spaces.length === 1 ? <Button onClick={() => openFolder(spaces[0].id, '')}>{t('recentHome.openSpace')}</Button> :
                    <Dropdown trigger={['click']} menu={{ items: spaces.map(space => ({ key: space.id, label: space.space_name })),
                      onClick: ({ key }: { key: string }) => openFolder(Number(key), '') }}>
                      <Button>{t('recentHome.openSpace')}</Button></Dropdown>
                ) : user.permissions.includes('space.write') && <Button onClick={() => setSetup(true)}>{t('recentHome.addSpace')}</Button>)}
              </div> : <CollectionFileView key={kind} viewMode={viewMode}
                groups={groups}
                onOpen={item => viewer.open(rowKey(item))}
                onOpenFolder={item => openFolder(item.spaceId, item.parentPath)}
                onDownloadSelection={onDownloadSelection}
                onDownload={item => void onDownload(item.spaceId, item)}
                favoriteAction={favoriteAction} onSelectionChange={setSelection}
                renderDetail={item => {
                  const eventTime = items.get(rowKey(item))?.eventTime;
                  if (!eventTime) return null;
                  const date = new Date(eventTime);
                  return <time dateTime={eventTime} title={date.toLocaleString(locale)}>{formatters.time.format(date)}</time>;
                }} />}
          </div>
        </div>
      </div>
      {opened && <FilePreview file={opened} spaceId={opened.spaceId} previous={viewer.previous} next={viewer.next}
        onNavigate={viewer.open} onClose={viewer.close} onDownload={() => void onDownload(opened.spaceId, opened)}
        location={{ label: formatSearchContext(opened), onOpenFolder: () => openFolder(opened.spaceId, opened.parentPath) }} />}
      {setup && <SpaceCreationFlow open canConnectStorage={user.role === 'admin'}
        onClose={() => setSetup(false)} onCreated={space => setPath('', space)} />}
    </div>
    <ExplorerStatusBar path="" selection={selection.filter(item => items.has(rowKey(item)))} onNavigate={() => {}}>{tasks}</ExplorerStatusBar>
  </>;
}
