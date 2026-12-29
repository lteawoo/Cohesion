import { IndexDialog, type IndexTarget } from '@/features/space/IndexDialog';
import SearchControls from '@/features/search/components/SearchControls';
import { useAuth } from '@/features/auth/useAuth';
import { SpaceConnectionNotice } from '@/features/space/SpaceConnectionNotice';
import { storagePathName } from '@/features/externalStorage/drivePath';
import React, { useEffect, useState, useRef, useCallback, useLayoutEffect, useMemo } from 'react';
import { Empty, App, Grid, Button, Menu, theme, Spin, Alert } from 'antd';
import { FolderOpenOutlined, DownloadOutlined, CopyOutlined, DeleteOutlined, EditOutlined, CloseOutlined, MoreOutlined, ShareAltOutlined, StarOutlined, StarFilled } from '@ant-design/icons';
import { MdDriveFileMove } from 'react-icons/md';
import { useLocation, useNavigate } from 'react-router';
import { useFavorites } from '@/features/favorites/useFavorites';
import type { FavoriteAction } from '../constants';
import { useBrowseStore } from '@/stores/browseStore';
import type { FileNode, SortConfig } from '../types';
import { useFileSelection } from '../hooks/useFileSelection';
import { useSelectedContent } from '../hooks/useSelectedContent';
import { useExplorerProgress } from '../hooks/useExplorerProgress';
import { useExplorerWindow } from '../hooks/useExplorerWindow';
import { useLibraryActivity } from '../hooks/useLibraryActivity';
import ExplorerStatusBar from './FolderContent/ExplorerStatusBar';
import { useFileOperations } from '../hooks/useFileOperations';
import { useDragAndDrop } from '../hooks/useDragAndDrop';
import { useContextMenu } from '../hooks/useContextMenu';
import { useBoxSelection } from '../hooks/useBoxSelection';
import { useModalManager } from '../hooks/useModalManager';
import { useExplorerViewMode } from '../hooks/useExplorerViewMode';
import { useSortedContent } from '../hooks/useSortedContent';
import { useBrowseHistoryNavigation } from '../hooks/useBrowseHistoryNavigation';
import RecentFilesHome from './Home/RecentFilesHome';
import { useExplorerPreview } from '../hooks/useExplorerPreview';
import { formatSearchContext, useSearchModeContent } from '../hooks/useSearchModeContent';
import { useTrashModalManager } from '../hooks/useTrashModalManager';
import DestinationPickerModal from './DestinationPickerModal';
import DownloadLinkManager from '@/features/downloadLinks/DownloadLinkManager';
import { normalizeRelativePath } from '../hooks/transferOperationsShared';
import FileRequestManager from '@/features/fileRequests/FileRequestManager';
import FolderContentToolbar, { FolderToolbarLocation } from './FolderContent/FolderContentToolbar';
import FolderContentTable from './FolderContent/FolderContentTable';
import FolderContentGrid from './FolderContent/FolderContentGrid';
import FilePreview from './FilePreview/FilePreview';
import TransferPanel from './FolderContent/TransferPanel';
import RenameModal from './FolderContent/RenameModal';
import CreateFolderModal from './FolderContent/CreateFolderModal';
import TrashModal from './FolderContent/TrashModal';
import UploadOverlay from './FolderContent/UploadOverlay';
import BoxSelectionOverlay from './FolderContent/BoxSelectionOverlay';
import { useContextMenuStore } from '@/stores/contextMenuStore';
import BottomSheet from '@/components/common/BottomSheet';
import { useTranslation } from 'react-i18next';

const LONG_PRESS_DURATION_MS = 420;
const TOUCH_PAN_THRESHOLD_PX = 8;
const DESKTOP_TOUCH_DOUBLE_TAP_WINDOW_MS = 320;
const DESKTOP_TOUCH_DOUBLE_CLICK_GUARD_MS = 480;
const DESKTOP_TOUCH_EVENT_WINDOW_MS = 700;
type BrowseLocationState = { fromSearchQuery?: string; fromSearchParams?: string; searchPosition?: unknown };
const EMPTY_SELECTION = new Set<string>();

const FolderContent: React.FC = () => {
  const { t } = useTranslation();
  const { message } = App.useApp();
  const { user } = useAuth();
  const [indexTarget, setIndexTarget] = useState<IndexTarget>();
  const { token } = theme.useToken();
  const location = useLocation();
  const navigate = useNavigate();
  const screens = Grid.useBreakpoint();
  const layoutMode = screens.lg ? 'desktop' : 'mobile';
  const isSearchMode = location.pathname === '/search';
  const locationState = location.state as BrowseLocationState | null;
  const incomingSearchQuery = typeof locationState?.fromSearchQuery === 'string'
    ? locationState.fromSearchQuery.trim()
    : '';
  const searchModeHelpText = t('folderContent.searchHint');

  // Store selectors
  const selectedPath = useBrowseStore((state) => state.selectedPath);
  const selectedSpace = useBrowseStore((state) => state.selectedSpace);
  const remoteStorage = !isSearchMode && selectedSpace?.source_kind;
  const canWriteFiles = !isSearchMode && selectedSpace?.can_write_files === true;
  const content = useBrowseStore((state) => state.content);
  const isLoading = useBrowseStore((state) => state.isLoading);
  const browseError = useBrowseStore((state) => state.error);
  const setPath = useBrowseStore((state) => state.setPath);
  const fetchSpaceContents = useBrowseStore((state) => state.fetchSpaceContents);
  const trashOpenRequest = useBrowseStore((state) => state.trashOpenRequest);
  const clearTrashOpenRequest = useBrowseStore((state) => state.clearTrashOpenRequest);

  const [downloadLinks, setDownloadLinks] = useState<{ spaceId: number; path?: string; files?: Pick<FileNode, 'path' | 'size'>[] } | null>(null);
  const canManageLinks = !isSearchMode && selectedSpace?.can_manage_download_links === true;
  const openFileLinks = canManageLinks && !isLoading && !browseError && selectedSpace
    ? (path: string) => setDownloadLinks({ spaceId: selectedSpace.id, path: normalizeRelativePath(path) })
    : undefined;
  const [fileRequestOpen, setFileRequestOpen] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const rootContainerRef = useRef<HTMLDivElement>(null);
  const selectionContainerRef = useRef<HTMLDivElement>(null);
  const itemsRef = useRef<Map<string, HTMLElement>>(new Map());

  // Local state
  const [viewMode, setViewMode] = useExplorerViewMode();
  const [sortConfig, setSortConfig] = useState<SortConfig>({
    sortBy: 'name',
    sortOrder: 'ascend',
  });
  const [isMobileSelectionMode, setIsMobileSelectionMode] = useState(false);
  const [isMobileActionsOpen, setIsMobileActionsOpen] = useState(false);
  const [overlayOffset, setOverlayOffset] = useState({ x: 0, y: 0 });
  const longPressTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const lastLongPressRef = useRef<{ path: string; expiresAt: number } | null>(null);
  const desktopTouchTapRef = useRef<{ path: string; at: number } | null>(null);
  const desktopTouchDoubleClickGuardRef = useRef<{ path: string; expiresAt: number } | null>(null);
  const recentDesktopTouchRef = useRef(0);
  const suppressTapUntilRef = useRef(0);
  const touchStartPointRef = useRef<{ x: number; y: number } | null>(null);
  const isTouchPanningRef = useRef(false);
  const selectedItemsRef = useRef<Set<string>>(new Set());
  const isMobileLayout = layoutMode === 'mobile';
  const isTouchInteraction = isMobileLayout;
  const isDesktopTouchFallbackEnabled = !isTouchInteraction && typeof navigator !== 'undefined' && navigator.maxTouchPoints > 0;

  // Modal management
  const { modals, openModal, closeModal, updateModalData } = useModalManager();
  // Context menus keep callbacks outside React. Discard them when their source changes.
  useLayoutEffect(() => () => useContextMenuStore.getState().closeContextMenu(),
    [selectedSpace?.id, selectedPath, canWriteFiles, canManageLinks]);
  const prevNavRef = useRef({ path: selectedPath, spaceId: selectedSpace?.id, canWriteFiles });

  // Custom hooks
  const { selectedItems, handleItemClick, setSelection, clearSelection } = useFileSelection();
  const {
    searchSource,
    sourceContent,
    resolveSearchResult,
    renderSearchName,
    renderSearchMeta,
    renderSearchGridMeta,
    activeErrorMessage,
    activeLoading,
  } = useSearchModeContent({
    viewport: selectionContainerRef,
    isSearchMode,
    browseContent: content,
    browseErrorMessage: browseError?.message ?? null,
    browseLoading: isLoading,
  });

  const clearLongPressTimer = useCallback(() => {
    if (longPressTimerRef.current) {
      clearTimeout(longPressTimerRef.current);
      longPressTimerRef.current = null;
    }
  }, []);

  const clearDesktopTouchTapState = useCallback(() => {
    desktopTouchTapRef.current = null;
  }, []);

  const handleClearSelection = useCallback(() => {
    clearSelection();
    setIsMobileSelectionMode(false);
    setIsMobileActionsOpen(false);
  }, [clearSelection]);

  const {
    handleRename: performRename,
    handleCreateFolder: performCreateFolder,
    handleDelete,
    handleBulkDelete,
    fetchTrashItems,
    handleTrashRestore,
    handleTrashDelete,
    handleTrashEmpty,
    handleMove,
    handleCopy,
    handleBulkDownload,
    handleFileDownload,
    handleCollectionDownload,
    handleFileUpload,
    cancelUpload,
    retryTransfer,
  } = useFileOperations(selectedPath, selectedSpace);

  const {
    isDragging,
    dragOverFolder,
    handleItemDragStart,
    handleItemDragEnd,
    handleFolderDragOver,
    handleFolderDragLeave,
    handleFolderDrop,
    handleDragEnter,
    handleDragLeave,
    handleDragOver,
    handleDrop,
  } = useDragAndDrop({
    onMove: handleMove,
    onFileUpload: handleFileUpload,
    selectedItems,
    currentPath: selectedPath,
    spaceId: selectedSpace?.id,
  });

  const handleNavigate = useCallback((path: string, space = selectedSpace) => {
    setPath(path, space);
  }, [selectedSpace, setPath]);

  // 정렬된 콘텐츠 (폴더 우선 + sortConfig)
  const sortedContent = useSortedContent(sourceContent, isSearchMode ? null : sortConfig);
  const spaceId = selectedSpace?.id;
  const progressSource = useCallback((path: string) => {
    if (isSearchMode) return resolveSearchResult(path);
    return spaceId && !remoteStorage ? { spaceId, path } : null;
  }, [isSearchMode, remoteStorage, resolveSearchResult, spaceId]);
  const previewScope = isSearchMode
    ? JSON.stringify(['search', searchSource.query, location.search])
    : selectedSpace && !browseError ? JSON.stringify([selectedSpace.id, selectedPath]) : null;
  const windowed = useExplorerWindow(sortedContent, viewMode, previewScope, selectionContainerRef, itemsRef, searchSource.restoreAnchor);
  const progressFor = useExplorerProgress(windowed.visible, progressSource, itemsRef, viewMode);
  const { file: previewRecord, previous: previousPreviewFile, next: nextPreviewFile, open: openPreview, close: closePreview } =
    useExplorerPreview(previewScope, sortedContent, selectionContainerRef, windowed.reveal);
  const searchPreviewFile = isSearchMode && previewRecord ? resolveSearchResult(previewRecord.path) : null;
  const previewFile = isSearchMode ? searchPreviewFile : previewRecord;
  const previewSpaceId = isSearchMode ? searchPreviewFile?.spaceId : selectedSpace?.id;

  const contentByPath = useMemo(() => {
    const next = new Map<string, FileNode>();
    sortedContent.forEach((item) => {
      next.set(item.path, item);
    });
    return next;
  }, [sortedContent]);
  const openItem = useCallback((record: FileNode) => {
    if (record.isDir) handleNavigate(record.path);
    else if (remoteStorage) void handleBulkDownload([record.path]);
    else openPreview(record.path);
  }, [handleNavigate, handleBulkDownload, openPreview, remoteStorage]);
  const { items: selectedFiles, filesOnly } = useSelectedContent(selectedItems, contentByPath);
  const selectedItem = selectedItems.size === 1 ? selectedFiles[0] : undefined;
  const { ready: favoritesReady, isFavorite, setFavorite } = useFavorites();
  const showContextMenu = useContextMenuStore(state => state.openContextMenu);
  const favoriteForTarget = useCallback((target: { spaceId: number; path: string }): FavoriteAction | undefined => {
    if (!favoritesReady) return;
    const spaceId = target.spaceId;
    const path = normalizeRelativePath(target.path);
    const pinned = isFavorite(spaceId, path);
    return {
      key: 'favorite', icon: pinned ? <StarFilled aria-hidden /> : <StarOutlined aria-hidden />,
      label: t(pinned ? 'favorites.remove' : 'favorites.add'),
      onClick: () => { void setFavorite(spaceId, path, !pinned).catch(() => message.error(t('favorites.updateFailed'))); },
    };
  }, [favoritesReady, isFavorite, setFavorite, message, t]);
  const favoriteAction = useCallback((record: FileNode) => {
    if (isSearchMode) {
      const target = resolveSearchResult(record.path);
      return target ? favoriteForTarget(target) : undefined;
    }
    return selectedSpace && !remoteStorage ? favoriteForTarget({ spaceId: selectedSpace.id, path: record.path }) : undefined;
  }, [favoriteForTarget, isSearchMode, remoteStorage, resolveSearchResult, selectedSpace]);
  const selectedFavorite = selectedItem && favoriteAction(selectedItem);
  const shareSelected = selectedSpace && openFileLinks && filesOnly
    ? () => {
      if (selectedFiles.length === 1) {
        openFileLinks(selectedFiles[0].path);
        return;
      }
      const files = selectedFiles.map(file => ({ path: normalizeRelativePath(file.path), size: file.size }));
      setDownloadLinks({ spaceId: selectedSpace.id, files });
    } : undefined;

  const { handleContextMenu, handleEmptyAreaContextMenu } = useContextMenu({
    selectedItems,
    sortedContent,
    canWriteFiles,
    onSetSelection: setSelection,
    callbacks: {
      onOpen: openItem,
      onExclude: user?.role === 'admin' && user.permissions.includes('server.config.write') && selectedSpace && !remoteStorage && !isSearchMode
        ? path => setIndexTarget({ id: selectedSpace.id, name: selectedSpace.space_name, folder: normalizeRelativePath(path) }) : undefined,
      favoriteAction,
      onShare: openFileLinks,
      onBulkShare: shareSelected,
      onDownload: (path: string) => {
        void handleBulkDownload([path]);
      },
      onCopy: (sources) => openModal('destination', { mode: 'copy', sources }),
      onMove: (sources) => openModal('destination', { mode: 'move', sources }),
      onRename: (record: FileNode) => {
        openModal('rename', { record, newName: record.name });
      },
      onDelete: handleDelete,
      onBulkDownload: () => handleBulkDownload(Array.from(selectedItems)),
      onBulkDelete: () => handleBulkDelete(Array.from(selectedItems)),
      onCreateFolder: () => openModal('createFolder', { folderName: '' }),
    },
  });

  useEffect(() => {
    if (!isSearchMode && selectedSpace) {
      useBrowseStore.getState().fetchSpaceContents(selectedSpace.id, selectedPath);
    }

    const currentNav = { path: selectedPath, spaceId: selectedSpace?.id, canWriteFiles };
    const prevNav = prevNavRef.current;
    const hasNavigated = prevNav.path !== currentNav.path || prevNav.spaceId !== currentNav.spaceId;

    if (hasNavigated || prevNav.canWriteFiles !== canWriteFiles) {
      // Effect 내부의 동기 setState 호출을 피하고 다음 프레임에 반영
      requestAnimationFrame(() => {
        setDownloadLinks(null);
        setFileRequestOpen(false);
        closeModal('destination');
        closeModal('rename');
        closeModal('createFolder');
        handleClearSelection();
      });
    }

    prevNavRef.current = currentNav;
  }, [selectedPath, selectedSpace, handleClearSelection, isSearchMode, canWriteFiles, closeModal]);

  const handleNavigateSearch = useCallback((query: string) => {
    const params = locationState?.fromSearchParams ?? new URLSearchParams({ q: query }).toString();
    navigate(`/search?${params}`, { state: { searchPosition: locationState?.searchPosition } });
  }, [navigate, locationState]);

  const {
    canGoBack,
    canGoForward,
    goBack: handleGoBack,
    goForward: handleGoForward,
  } = useBrowseHistoryNavigation({
    reveal: windowed.reveal,
    viewportRef: selectionContainerRef,
    itemsRef,
    isLoading,
    isSearchMode,
    selectedPath,
    selectedSpaceId: selectedSpace?.id,
    incomingSearchQuery,
    onNavigate: handleNavigate,
    onNavigateSearch: handleNavigateSearch,
  });

  const refreshCurrentFolder = useCallback(async () => {
    if (!selectedSpace || isSearchMode) {
      return;
    }
    await fetchSpaceContents(selectedSpace.id, selectedPath, 'changed');
  }, [fetchSpaceContents, isSearchMode, selectedPath, selectedSpace]);

  const libraryActivity = useLibraryActivity(isSearchMode ? undefined : selectedSpace?.id, async () => {
    if (!selectedSpace) return;
    // A pending navigation may have started before this revision was recorded.
    if (useBrowseStore.getState().isLoading) return false;
    await fetchSpaceContents(selectedSpace.id, selectedPath, true);
    const listing = useBrowseStore.getState();
    if (listing.error || listing.isLoading) return false;
    if (listing.selectedSpace?.id !== selectedSpace.id || listing.selectedPath !== selectedPath) return;
    const current = selectedItemsRef.current;
    if (!current.size) return;
    const paths = new Set(listing.content.map(file => file.path));
    const remaining = new Set([...current].filter(path => paths.has(path)));
    if (remaining.size !== current.size) {
      if (remaining.size) setSelection(remaining);
      else handleClearSelection();
    }
  });

  const {
    isTrashModalOpen,
    trashItems,
    selectedTrashIds,
    isTrashLoading,
    isTrashProcessing,
    setSelectedTrashIds,
    handleCloseTrash,
    handleTrashRestoreConfirm,
    handleTrashDeleteConfirm,
    handleTrashEmptyConfirm,
  } = useTrashModalManager({
    selectedSpace: canWriteFiles ? selectedSpace : undefined,
    isSearchMode,
    trashOpenRequest,
    clearTrashOpenRequest,
    fetchTrashItems,
    handleTrashRestore,
    handleTrashDelete,
    handleTrashEmpty,
    refreshCurrentFolder,
  });

  const isAnyModalOpen = !!indexTarget || fileRequestOpen ||
    modals.destination.visible || modals.rename.visible || modals.createFolder.visible || isTrashModalOpen || (canManageLinks && downloadLinks?.spaceId === selectedSpace?.id);

  // Box selection (Grid 뷰 전용)
  const { isSelecting, selectionBox, wasRecentlySelecting } = useBoxSelection({
    intersect: windowed.intersect,
    enabled: !previewFile && !isSearchMode && viewMode === 'grid' && !isTouchInteraction && !isAnyModalOpen,
    startAreaRef: rootContainerRef,
    startAreaOutsetPx: 16,
    containerRef: selectionContainerRef,
    itemsRef,
    selectedItems,
    onSelectionChange: setSelection,
  });

  // itemsRef 메모리 정리 (sortedContent 변경 시)
  useEffect(() => {
    const itemsMap = itemsRef.current;

    // Map에서 더 이상 존재하지 않는 path 제거
    itemsMap.forEach((_, path) => {
      if (!contentByPath.has(path)) {
        itemsMap.delete(path);
      }
    });
  }, [contentByPath]);

  useEffect(() => {
    selectedItemsRef.current = selectedItems;
  }, [selectedItems]);

  useEffect(() => {
    return () => {
      clearLongPressTimer();
      clearDesktopTouchTapState();
    };
  }, [clearDesktopTouchTapState, clearLongPressTimer]);



  useLayoutEffect(() => {
    const rootElement = rootContainerRef.current;
    const selectionElement = selectionContainerRef.current;
    if (!rootElement || !selectionElement) {
      const resetFrame = window.requestAnimationFrame(() => {
        setOverlayOffset((prev) => (prev.x === 0 && prev.y === 0 ? prev : { x: 0, y: 0 }));
      });
      return () => {
        window.cancelAnimationFrame(resetFrame);
      };
    }

    const updateOffsets = () => {
      const rootRect = rootElement.getBoundingClientRect();
      const selectionRect = selectionElement.getBoundingClientRect();
      const nextX = (selectionRect.left - rootRect.left) - selectionElement.scrollLeft;
      const nextY = (selectionRect.top - rootRect.top) - selectionElement.scrollTop;
      setOverlayOffset((prev) => (
        prev.x === nextX && prev.y === nextY ? prev : { x: nextX, y: nextY }
      ));
    };

    const frame = window.requestAnimationFrame(() => {
      updateOffsets();
    });

    const resizeObserver = new ResizeObserver(() => {
      updateOffsets();
    });
    resizeObserver.observe(rootElement);
    resizeObserver.observe(selectionElement);

    selectionElement.addEventListener('scroll', updateOffsets, { passive: true });
    window.addEventListener('resize', updateOffsets);

    return () => {
      window.cancelAnimationFrame(frame);
      resizeObserver.disconnect();
      selectionElement.removeEventListener('scroll', updateOffsets);
      window.removeEventListener('resize', updateOffsets);
    };
  }, [selectedSpace]);

  const toggleItemSelection = useCallback((path: string) => {
    const next = new Set(selectedItemsRef.current);
    if (next.has(path)) {
      next.delete(path);
    } else {
      next.add(path);
    }
    setSelection(next);
    setIsMobileSelectionMode(isTouchInteraction && next.size > 0);
  }, [isTouchInteraction, setSelection]);

  const handleExplorerKey = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (isSearchMode || isAnyModalOpen || (event.key !== ' ' && event.key !== 'Enter')) return;
    // Only handle focused rows/cards. Nested actions keep their own key bindings.
    const path = (event.target as HTMLElement).dataset.explorerItem;
    const record = path && contentByPath.get(path);
    if (!record) return;
    event.preventDefault();
    event.stopPropagation();
    if (event.repeat) return;
    if (event.key === ' ') {
      toggleItemSelection(record.path);
    } else {
      if (isTouchInteraction) handleClearSelection();
      openItem(record);
    }
  };

  const armToolbarInteractionGuard = useCallback(() => {
    suppressTapUntilRef.current = Date.now() + 700;
  }, []);

  const compactActions = screens.xl === false;
  const openSelectionButton = selectedItem && (
    <Button size="small" icon={isTouchInteraction ? undefined : <FolderOpenOutlined aria-hidden />} onClick={() => {
      if (isTouchInteraction) {
        armToolbarInteractionGuard();
        handleClearSelection();
      }
      openItem(selectedItem);
    }}>
      {t('browseMenu.open')}
    </Button>
  );
  const showMobileSelectionBar =
    !isSearchMode && isTouchInteraction && selectedItems.size > 0;
  const showDesktopSelectionBar = !isSearchMode && !isTouchInteraction && selectedItems.size > 0;
  const topRowHeight = isMobileLayout ? 44 : 52;
  const topRowOffset = 8;
  const topRowSlotHeight = topRowHeight + topRowOffset + (isMobileLayout ? topRowHeight : 0);
  const moveActionIcon = <MdDriveFileMove aria-hidden size={18} />;

  const hasContent = sortedContent.length > 0;
  const shouldShowCenteredLoading = activeLoading && !hasContent;
  const shouldShowInlineError = !activeLoading && hasContent && Boolean(activeErrorMessage);
  const shouldShowFullError = !activeLoading && !hasContent && Boolean(activeErrorMessage);
  const shouldShowEmpty = !activeLoading && !activeErrorMessage && !hasContent;
  const shouldShowLoadingOverlay = !isSearchMode && isLoading && hasContent;
  const showSearchSummary = isSearchMode && searchSource.hasEnoughQuery && hasContent;
  const showSearchLoadMore = showSearchSummary && (searchSource.hasMore || searchSource.isSearching || activeErrorMessage);

  const handleRetryContentLoad = useCallback(() => {
    if (isSearchMode || !selectedSpace) {
      return;
    }
    void fetchSpaceContents(selectedSpace.id, selectedPath);
  }, [fetchSpaceContents, isSearchMode, selectedPath, selectedSpace]);

  const handleMobileLongPressStart = useCallback((record: FileNode) => {
    if (isSearchMode || !isTouchInteraction || isMobileSelectionMode) {
      return;
    }
    clearLongPressTimer();
    longPressTimerRef.current = setTimeout(() => {
      clearDesktopTouchTapState();
      lastLongPressRef.current = {
        path: record.path,
        expiresAt: Date.now() + 900,
      };
      setIsMobileSelectionMode(true);
      setSelection(new Set([record.path]));
    }, LONG_PRESS_DURATION_MS);
  }, [isMobileSelectionMode, isSearchMode, isTouchInteraction, clearLongPressTimer, clearDesktopTouchTapState, setSelection]);

  const handleTouchInteractionEnd = useCallback(() => {
    clearLongPressTimer();
  }, [clearLongPressTimer]);

  const handleSelectionTouchStartCapture = useCallback((event: React.TouchEvent<HTMLDivElement>) => {
    if (!isTouchInteraction && !isDesktopTouchFallbackEnabled) {
      return;
    }
    const touch = event.touches[0];
    if (!touch) {
      return;
    }
    if (isDesktopTouchFallbackEnabled) {
      recentDesktopTouchRef.current = Date.now();
    }
    touchStartPointRef.current = { x: touch.clientX, y: touch.clientY };
    isTouchPanningRef.current = false;
  }, [isDesktopTouchFallbackEnabled, isTouchInteraction]);

  const handleSelectionTouchMoveCapture = useCallback((event: React.TouchEvent<HTMLDivElement>) => {
    if (!isTouchInteraction && !isDesktopTouchFallbackEnabled) {
      return;
    }
    const touch = event.touches[0];
    const startPoint = touchStartPointRef.current;
    if (!touch || !startPoint) {
      return;
    }
    const deltaX = Math.abs(touch.clientX - startPoint.x);
    const deltaY = Math.abs(touch.clientY - startPoint.y);
    if (deltaX > TOUCH_PAN_THRESHOLD_PX || deltaY > TOUCH_PAN_THRESHOLD_PX) {
      isTouchPanningRef.current = true;
      clearLongPressTimer();
      clearDesktopTouchTapState();
    }
  }, [isDesktopTouchFallbackEnabled, isTouchInteraction, clearDesktopTouchTapState, clearLongPressTimer]);

  const handleSelectionTouchEndCapture = useCallback(() => {
    if (!isTouchInteraction && !isDesktopTouchFallbackEnabled) {
      return;
    }
    clearLongPressTimer();
    if (isTouchPanningRef.current) {
      suppressTapUntilRef.current = Math.max(suppressTapUntilRef.current, Date.now() + 250);
      clearDesktopTouchTapState();
    }
    isTouchPanningRef.current = false;
    touchStartPointRef.current = null;
  }, [isDesktopTouchFallbackEnabled, isTouchInteraction, clearDesktopTouchTapState, clearLongPressTimer]);

  const handleItemActivate = useCallback((path: string) => {
    const record = contentByPath.get(path);
    if (!record || isAnyModalOpen || (isTouchInteraction && isMobileSelectionMode)) {
      return;
    }

    openItem(record);
  }, [contentByPath, isAnyModalOpen, isMobileSelectionMode, isTouchInteraction, openItem]);

  const handleItemDoubleClick = useCallback((path: string) => {
    const guard = desktopTouchDoubleClickGuardRef.current;
    if (guard?.path === path) {
      if (Date.now() <= guard.expiresAt) {
        return;
      }
      desktopTouchDoubleClickGuardRef.current = null;
    }

    handleItemActivate(path);
  }, [handleItemActivate]);

  const openSearchResultLocation = searchSource.openResult;
  const handleSearchResultActivate = useCallback((path: string) => {
    const item = resolveSearchResult(path);
    if (!item || isAnyModalOpen) return;

    if (item.isDir) {
      openSearchResultLocation(item);
    } else {
      openPreview(path);
    }
  }, [isAnyModalOpen, openPreview, openSearchResultLocation, resolveSearchResult]);

  const handleItemTap = useCallback((e: React.MouseEvent<HTMLElement>, record: FileNode, index: number) => {
    const target = e.target as HTMLElement;
    if (target.closest('[data-item-action="true"]')) {
      clearDesktopTouchTapState();
      e.preventDefault();
      e.stopPropagation();
      return;
    }

    if (Date.now() < suppressTapUntilRef.current) {
      clearDesktopTouchTapState();
      e.preventDefault();
      e.stopPropagation();
      return;
    }

    if (isAnyModalOpen) {
      clearDesktopTouchTapState();
      e.preventDefault();
      e.stopPropagation();
      return;
    }

    if (isSearchMode) {
      clearDesktopTouchTapState();
      handleSearchResultActivate(record.path);
      return;
    }

    if (!isTouchInteraction) {
      const isDesktopTouchEvent = isDesktopTouchFallbackEnabled
        && (Date.now() - recentDesktopTouchRef.current <= DESKTOP_TOUCH_EVENT_WINDOW_MS);
      const hasModifier = e.altKey || e.ctrlKey || e.metaKey || e.shiftKey;
      if (isDesktopTouchEvent && !hasModifier) {
        const now = Date.now();
        const lastTap = desktopTouchTapRef.current;
        if (lastTap && lastTap.path === record.path && (now - lastTap.at) <= DESKTOP_TOUCH_DOUBLE_TAP_WINDOW_MS) {
          clearDesktopTouchTapState();
          desktopTouchDoubleClickGuardRef.current = {
            path: record.path,
            expiresAt: now + DESKTOP_TOUCH_DOUBLE_CLICK_GUARD_MS,
          };
          handleItemActivate(record.path);
          return;
        }
        desktopTouchTapRef.current = { path: record.path, at: now };
      } else {
        clearDesktopTouchTapState();
      }
      handleItemClick(e, record, index, sortedContent);
      return;
    }

    const lastLongPress = lastLongPressRef.current;
    if (lastLongPress) {
      if (Date.now() > lastLongPress.expiresAt) {
        lastLongPressRef.current = null;
      } else if (lastLongPress.path === record.path) {
        lastLongPressRef.current = null;
        e.preventDefault();
        e.stopPropagation();
        return;
      }
    }

    if (isMobileSelectionMode) {
      clearDesktopTouchTapState();
      toggleItemSelection(record.path);
      return;
    }

    if (record.isDir) {
      clearDesktopTouchTapState();
      handleNavigate(record.path);
      handleClearSelection();
      return;
    }

    clearDesktopTouchTapState();
    openItem(record);
    setIsMobileActionsOpen(false);
  }, [
    clearDesktopTouchTapState,
    isAnyModalOpen,
    isDesktopTouchFallbackEnabled,
    isTouchInteraction,
    isMobileSelectionMode,
    isSearchMode,
    handleItemActivate,
    handleClearSelection,
    handleItemClick,
    handleNavigate,
    openItem,
    handleSearchResultActivate,
    sortedContent,
    toggleItemSelection,
  ]);

  const handleItemContextMenu = useCallback((e: React.MouseEvent<HTMLElement>, record: FileNode) => {
    if (isSearchMode && !isAnyModalOpen) {
      e.preventDefault();
      e.stopPropagation();
      const action = favoriteAction(record);
      if (action) showContextMenu(e.clientX, e.clientY, [action]);
      return;
    }
    if (isTouchInteraction || isAnyModalOpen) {
      e.preventDefault();
      return;
    }
    handleContextMenu(e, record);
  }, [isSearchMode, isTouchInteraction, isAnyModalOpen, handleContextMenu, favoriteAction, showContextMenu]);

  const handleContainerContextMenu = useCallback((e: React.MouseEvent) => {
    if (isSearchMode || isTouchInteraction || isAnyModalOpen) {
      e.preventDefault();
      return;
    }
    handleEmptyAreaContextMenu(e);
  }, [isSearchMode, isTouchInteraction, isAnyModalOpen, handleEmptyAreaContextMenu]);

  // Modal wrapper handlers
  const handleRenameConfirm = async () => {
    const { record, newName } = modals.rename.data;
    if (!record || !newName.trim()) {
      message.error(t('folderContent.renameRequired'));
      return;
    }
    await performRename(record.path, newName.trim());
    closeModal('rename');
    handleClearSelection();
  };

  const handleCreateFolderConfirm = async () => {
    const { folderName } = modals.createFolder.data;
    if (!folderName.trim()) {
      message.error(t('folderContent.folderNameRequired'));
      return;
    }
    await performCreateFolder(selectedPath, folderName.trim());
    closeModal('createFolder');
  };

  const handleMoveConfirm = async (destination: string, destinationSpace?: import('@/features/space/types').Space) => {
    await handleMove(modals.destination.data.sources, destination, destinationSpace);
    closeModal('destination');
    handleClearSelection();
  };

  const handleCopyConfirm = async (destination: string, destinationSpace?: import('@/features/space/types').Space) => {
    await handleCopy(modals.destination.data.sources, destination, destinationSpace);
    closeModal('destination');
    handleClearSelection();
  };

  const handleDestinationCancel = () => {
    suppressTapUntilRef.current = Date.now() + 700;
    const preservedSources = [...modals.destination.data.sources];
    closeModal('destination');

    // 모달 닫힘 과정에서 발생할 수 있는 클릭 이벤트 후 selection 복원
    setTimeout(() => {
      setSelection(new Set(preservedSources));
    }, 0);
  };

  // File input handlers
  const handleFileSelect = (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = e.target.files;
    if (files && files.length > 0) {
      void handleFileUpload(Array.from(files), selectedPath);
      e.target.value = '';
    }
  };

  const handleUploadClick = () => {
    fileInputRef.current?.click();
  };

  // Container click handler
  const handleContainerClick = (e: React.MouseEvent) => {
    if (Date.now() < suppressTapUntilRef.current) {
      return;
    }

    // 모바일 선택모드에서는 배경 탭으로 선택 해제하지 않는다.
    if (isTouchInteraction && isMobileSelectionMode) {
      return;
    }

    // 어떤 모달이든 열려 있으면 selection을 유지 (모달 조작 중 해제 방지)
    if (isAnyModalOpen) {
      return;
    }

    // 박스 선택 직후에는 무시
    if (wasRecentlySelecting) {
      return;
    }

    const target = e.target as HTMLElement;
    const isCard = target.closest('.ant-card');
    const isTableRow = target.closest('tr');
    const isButton = target.closest('button');
    const isInput = target.closest('input');
    const isModalContent = target.closest('.ant-modal');
    const isSelectionToolbar = target.closest('[data-selection-toolbar="true"]');
    const isMobileSelectionBar = target.closest('[data-mobile-selection-bar="true"]');
    const isPathBar = target.closest('[data-path-bar="true"]');

    // 모달 내부 클릭은 React portal 이벤트 버블링으로 들어오므로 선택 해제 대상에서 제외
    if (isModalContent) {
      return;
    }

    if (isSelectionToolbar) {
      return;
    }

    if (isMobileSelectionBar) {
      return;
    }

    if (isPathBar) {
      return;
    }

    // 카드, 테이블 행, 버튼, 입력 필드가 아닌 빈 영역만 선택 해제
    if (!isCard && !isTableRow && !isButton && !isInput) {
      handleClearSelection();
      return;
    }
  };

  const transferPanel = (
    <TransferPanel isMobile={isMobileLayout} onCancelUpload={cancelUpload} onRetryTransfer={retryTransfer}
      activity={libraryActivity.report} activityUnavailable={libraryActivity.unavailable} activityLoading={libraryActivity.loading} />
  );

  // Browse 모드에서만 Space 선택 필수
  if (!selectedSpace && !isSearchMode) {
    return (
      <div style={{ height: '100%', display: 'flex', flexDirection: 'column' }}>
        <RecentFilesHome onDownload={handleFileDownload} onDownloadSelection={handleCollectionDownload} tasks={transferPanel} favoriteAction={favoriteForTarget}
          revisions={JSON.stringify(libraryActivity.report?.spaces.map(space => [space.spaceId, space.revision, space.offline])) ?? ''} />
      </div>
    );
  }

  const folderLocationSegments = [selectedSpace?.space_name, ...selectedPath.split('/').filter(Boolean).map(part => storagePathName(part, remoteStorage))];
  const externalLabel = remoteStorage ? t('externalStorage.readOnly') : undefined;
  const toolbarLocation = isSearchMode
    ? { name: t('mainLayout.search'), parentPath: '' }
    : { name: folderLocationSegments.at(-1) ?? '', parentPath: folderLocationSegments.slice(0, -1).join(' / ') };

  return (
    <div
      ref={rootContainerRef}
      style={{ display: 'flex', flexDirection: 'column', gap: '16px', position: 'relative', height: '100%', minHeight: 0 }}
      onDragEnter={canWriteFiles ? handleDragEnter : undefined}
      onDragLeave={canWriteFiles ? handleDragLeave : undefined}
      onDragOver={canWriteFiles ? handleDragOver : undefined}
      onDrop={canWriteFiles ? handleDrop : undefined}
      onContextMenu={handleContainerContextMenu}
      onClick={handleContainerClick}
      onKeyDown={(event) => {
        if (event.key === 'Escape' && previewFile && !isMobileLayout && !isAnyModalOpen) {
          event.stopPropagation();
          closePreview();
        }
      }}
    >
      {indexTarget && <IndexDialog target={indexTarget} onClose={() => setIndexTarget(undefined)} />}
      {canManageLinks && downloadLinks && downloadLinks.spaceId === selectedSpace?.id && (
        <DownloadLinkManager key={JSON.stringify(downloadLinks)} {...downloadLinks} onClose={() => setDownloadLinks(null)} />
      )}
      {fileRequestOpen && canWriteFiles && selectedSpace && <FileRequestManager key={`request:${selectedSpace.id}:${selectedPath}`} spaceId={selectedSpace.id} spaceName={selectedSpace.space_name} folder={selectedPath} onClose={() => setFileRequestOpen(false)} />}
      {canWriteFiles && <input
        ref={fileInputRef}
        type="file"
        multiple
        style={{ display: 'none' }}
        onChange={handleFileSelect}
      />}

      {!previewFile && !isSearchMode && selectedSpace && <SpaceConnectionNotice key={selectedSpace.id} space={selectedSpace} banner />}
      <div hidden={!!previewFile} style={{ height: topRowSlotHeight, flexShrink: 0 }}>
        {showMobileSelectionBar && (
          <div style={{ height: topRowHeight, display: 'flex', alignItems: 'center' }}>
            <FolderToolbarLocation {...toolbarLocation} readOnlyLabel={externalLabel} />
          </div>
        )}
        {showMobileSelectionBar ? (
          <div
            data-selection-toolbar="true"
            data-selection-exclude="true"
            data-mobile-selection-bar="true"
            onClick={(e) => e.stopPropagation()}
            onTouchStart={(e) => e.stopPropagation()}
            onPointerDownCapture={(e) => {
              const target = e.target as HTMLElement;
              const isButtonTarget = Boolean(target.closest('button'));
              if (!isButtonTarget) {
                e.stopPropagation();
                suppressTapUntilRef.current = Date.now() + 700;
              }
            }}
            onTouchStartCapture={(e) => {
              const target = e.target as HTMLElement;
              const isButtonTarget = Boolean(target.closest('button'));
              if (!isButtonTarget) {
                e.stopPropagation();
                suppressTapUntilRef.current = Date.now() + 700;
              }
            }}
            onClickCapture={(e) => {
              const target = e.target as HTMLElement;
              const isButtonTarget = Boolean(target.closest('button'));
              if (!isButtonTarget) {
                e.stopPropagation();
                suppressTapUntilRef.current = Date.now() + 700;
              }
            }}
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'flex-start',
              flexWrap: 'nowrap',
              gap: 4,
              width: '100%',
              height: topRowHeight,
              marginTop: topRowOffset,
              padding: '0 4px',
              background: token.colorBgElevated,
              border: `1px solid ${token.colorBorder}`,
              borderRadius: 8,
              overflowX: 'auto',
              overflowY: 'hidden',
            }}
          >
            <Button
              size="small"
              icon={<CloseOutlined />}
              aria-label={t('folderContent.clearSelection')}
              title={t('folderContent.clearSelection')}
              onClick={() => {
                armToolbarInteractionGuard();
                handleClearSelection();
              }}
            />
            <span style={{ fontWeight: 600, color: token.colorText, whiteSpace: 'nowrap' }}>
              {t('folderContent.selectedCount', { count: selectedItems.size })}
            </span>
            {openSelectionButton}
            <Button
              size="small"
              aria-label={t('folderContent.download')}
              title={t('folderContent.download')}
              onClick={() => {
                armToolbarInteractionGuard();
                handleBulkDownload(Array.from(selectedItems));
              }}
            >
              {t('folderContent.download')}
            </Button>
            {(canWriteFiles || shareSelected || selectedFavorite) && (
              <Button
                size="small"
                aria-label={t('browseMenu.more')}
                title={t('browseMenu.more')}
                icon={<MoreOutlined />}
                style={{ marginLeft: 'auto' }}
                onClick={() => {
                  armToolbarInteractionGuard();
                  setIsMobileActionsOpen(true);
                }}
              />
            )}
          </div>
        ) : showDesktopSelectionBar ? (
          <div
            data-selection-toolbar="true"
            data-selection-exclude="true"
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'flex-start',
              flexWrap: 'nowrap',
              gap: 8,
              width: '100%',
              height: topRowHeight,
              marginTop: topRowOffset,
              padding: '0 12px',
              background: token.colorBgElevated,
              border: `1px solid ${token.colorBorder}`,
              borderRadius: 8,
              overflowX: 'auto',
              overflowY: 'hidden',
            }}
          >
            <Button
              size="small"
              icon={<CloseOutlined />}
              aria-label={t('folderContent.clearSelection')}
              title={t('folderContent.clearSelection')}
              onClick={handleClearSelection}
            />
            <span style={{ fontWeight: 600, color: token.colorText, whiteSpace: 'nowrap' }}>
              {t('folderContent.selectedCount', { count: selectedItems.size })}
            </span>
            {openSelectionButton}
            {selectedFavorite && <Button size="small" icon={selectedFavorite.icon}
              aria-label={selectedFavorite.label} title={selectedFavorite.label} onClick={selectedFavorite.onClick} />}
            <Button size="small" icon={<DownloadOutlined />} onClick={() => handleBulkDownload(Array.from(selectedItems))}>
              {t('folderContent.download')}
            </Button>
            {shareSelected && <Button size="small" icon={<ShareAltOutlined aria-hidden />} onClick={shareSelected}
              aria-label={t('downloadLink.create')} title={t('downloadLink.create')}>
              {!compactActions && t('downloadLink.create')}
            </Button>}
            {canWriteFiles && (
              <Button size="small" icon={<CopyOutlined />} onClick={() => openModal('destination', { mode: 'copy', sources: Array.from(selectedItems) })}>
                {t('folderContent.copy')}
              </Button>
            )}
            {canWriteFiles && (
              <Button size="small" icon={moveActionIcon} onClick={() => openModal('destination', { mode: 'move', sources: Array.from(selectedItems) })}>
                {t('folderContent.move')}
              </Button>
            )}
            {canWriteFiles && selectedItems.size === 1 && (
              <Button
                size="small"
                icon={<EditOutlined />}
                aria-label={t('folderContent.rename')}
                title={t('folderContent.rename')}
                onClick={() => {
                  const path = Array.from(selectedItems)[0];
                  const record = sortedContent.find(item => item.path === path);
                  if (record) {
                    openModal('rename', { record, newName: record.name });
                  }
                }}
              >
                {!compactActions && t('folderContent.rename')}
              </Button>
            )}
            {canWriteFiles && (
              <Button size="small" icon={<DeleteOutlined />} danger onClick={() => handleBulkDelete(Array.from(selectedItems))}
                aria-label={t('folderContent.moveToTrash')} title={t('folderContent.moveToTrash')}>
                {!compactActions && t('folderContent.moveToTrash')}
              </Button>
            )}
          </div>
        ) : (
          <div style={{ height: isMobileLayout ? topRowSlotHeight : topRowHeight }}>
              <FolderContentToolbar
                searchControls={isSearchMode ? <SearchControls /> : undefined}
                location={{ ...toolbarLocation, readOnlyLabel: externalLabel }}
                viewMode={viewMode}
                sortConfig={sortConfig}
                canUpload={canWriteFiles}
                canGoBack={canGoBack}
                canGoForward={canGoForward}
                compact={isMobileLayout}
                onGoBack={handleGoBack}
                onGoForward={handleGoForward}
                onUpload={handleUploadClick}
                onManageLinks={canManageLinks && selectedSpace ? () => setDownloadLinks({ spaceId: selectedSpace.id }) : undefined}
                onFileRequest={() => setFileRequestOpen(true)}
                onCreateFolder={() => openModal('createFolder', { folderName: '' })}
                onViewModeChange={setViewMode}
                onSortChange={setSortConfig}
              />
          </div>
        )}
      </div>

      <div style={{ display: 'flex', gap: 16, flex: 1, minWidth: 0, minHeight: 0 }}>
        <div
          hidden={!!previewFile}
          ref={selectionContainerRef}
          tabIndex={-1}
          data-testid="folder-content-scroll"
          onKeyDownCapture={handleExplorerKey}
          onScroll={isTouchInteraction || isDesktopTouchFallbackEnabled ? handleTouchInteractionEnd : undefined}
          onTouchStartCapture={isTouchInteraction || isDesktopTouchFallbackEnabled ? handleSelectionTouchStartCapture : undefined}
          onTouchMoveCapture={isTouchInteraction || isDesktopTouchFallbackEnabled ? handleSelectionTouchMoveCapture : undefined}
          onTouchEndCapture={isTouchInteraction || isDesktopTouchFallbackEnabled ? handleSelectionTouchEndCapture : undefined}
          onTouchCancelCapture={isTouchInteraction || isDesktopTouchFallbackEnabled ? handleSelectionTouchEndCapture : undefined}
          style={{
            position: 'relative',
            flex: 1,
            minWidth: 0,
            minHeight: 0,
            overflowY: 'auto',
            overflowAnchor: windowed.position ? 'none' : undefined,
            overflowX: 'hidden',
            touchAction: isTouchInteraction ? 'pan-y' : undefined,
            WebkitOverflowScrolling: 'touch',
            paddingBottom: 4,
          }}
        >
          {shouldShowCenteredLoading ? (
            <div style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
              <Spin size="large" />
            </div>
          ) : shouldShowFullError ? (
            <div style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
              <Empty description={activeErrorMessage ?? (isSearchMode ? t('folderContent.loadSearchFailed') : t('folderContent.loadFolderFailed'))}>
                <Button size="small" onClick={isSearchMode ? searchSource.loadMore : handleRetryContentLoad}>{t('folderContent.retry')}</Button>
              </Empty>
            </div>
          ) : shouldShowEmpty ? (
            <div style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
              <Empty
                description={
                  isSearchMode
                    ? (searchSource.hasEnoughQuery ? t('folderContent.noSearchResults') : searchModeHelpText)
                    : t('folderContent.folderEmpty')
                }
              />
            </div>
          ) : (
            <div style={{ position: 'relative', minHeight: '100%' }}>
              {shouldShowInlineError && !isSearchMode && (
                <div style={{ marginBottom: 12 }}>
                  <Alert
                    type="warning"
                    showIcon
                    title={t('folderContent.latestFolderLoadFailed')}
                    description={activeErrorMessage ?? undefined}
                    action={
                      <Button size="small" onClick={handleRetryContentLoad}>{t('folderContent.retryShort')}</Button>
                    }
                  />
                </div>
              )}
              {showSearchSummary && (
                <div
                  style={{
                    marginBottom: 12,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 12,
                    flexWrap: 'wrap',
                  }}
                >
                  <span style={{ fontSize: 13, fontWeight: 600, color: token.colorTextSecondary }}>
                    {t('folderContent.searchSummary', {
                      count: searchSource.resultCount,
                    })}
                  </span>
                </div>
              )}
              <div {...windowed.container}>
                {viewMode === 'table' ? (
                  <FolderContentTable
                    itemsRef={itemsRef}
                    dataSource={windowed.visible}
                    position={windowed.position}
                    progressFor={progressFor}
                    loading={false}
                    selectedItems={isSearchMode ? EMPTY_SELECTION : selectedItems}
                    dragOverFolder={isSearchMode ? null : dragOverFolder}
                    onItemClick={handleItemTap}
                    onItemDoubleClick={isSearchMode ? handleSearchResultActivate : handleItemDoubleClick}
                    onItemTouchStart={(record) => handleMobileLongPressStart(record)}
                    onItemTouchEnd={handleTouchInteractionEnd}
                    onItemTouchCancel={handleTouchInteractionEnd}
                    onContextMenu={handleItemContextMenu}
                    onItemDragStart={handleItemDragStart}
                    onItemDragEnd={handleItemDragEnd}
                    onFolderDragOver={handleFolderDragOver}
                    onFolderDragLeave={handleFolderDragLeave}
                    onFolderDrop={handleFolderDrop}
                    disableDrag
                    canWriteFiles={canWriteFiles}
                    favoriteAction={favoriteAction}
                    onItemShare={openFileLinks}
                    onItemDownload={isSearchMode ? undefined : (record) => handleBulkDownload([record.path])}
                    onItemCopy={isSearchMode ? undefined : (record) => openModal('destination', { mode: 'copy', sources: [record.path] })}
                    onItemMove={isSearchMode ? undefined : (record) => openModal('destination', { mode: 'move', sources: [record.path] })}
                    onItemRename={isSearchMode ? undefined : (record) => openModal('rename', { record, newName: record.name })}
                    onItemDelete={isSearchMode ? undefined : handleDelete}
                    showActions={!isSearchMode}
                    keyboardActivation
                    rowKeyResolver={isSearchMode ? ((record) => record.path) : undefined}
                    renderName={isSearchMode ? renderSearchName : undefined}
                    renderMeta={isSearchMode ? renderSearchMeta : undefined}
                    emptyText={isSearchMode ? (searchSource.hasEnoughQuery ? t('folderContent.noSearchResults') : searchModeHelpText) : undefined}
                  />
                ) : (
                  <FolderContentGrid
                    dataSource={windowed.visible}
                    position={windowed.position}
                    progressFor={progressFor}
                    loading={false}
                    selectedItems={isSearchMode ? EMPTY_SELECTION : selectedItems}
                    dragOverFolder={isSearchMode ? null : dragOverFolder}
                    onItemClick={handleItemTap}
                    onItemDoubleClick={isSearchMode ? handleSearchResultActivate : handleItemDoubleClick}
                    onItemTouchStart={(record) => handleMobileLongPressStart(record)}
                    onItemTouchEnd={handleTouchInteractionEnd}
                    onItemTouchCancel={handleTouchInteractionEnd}
                    onContextMenu={handleItemContextMenu}
                    onItemDragStart={handleItemDragStart}
                    onItemDragEnd={handleItemDragEnd}
                    onFolderDragOver={handleFolderDragOver}
                    onFolderDragLeave={handleFolderDragLeave}
                    onFolderDrop={handleFolderDrop}
                    itemsRef={itemsRef}
                    disableDrop={!canWriteFiles}
                    disableDraggable={isSearchMode || isSelecting || isTouchInteraction || !canWriteFiles}
                    renderName={isSearchMode ? renderSearchName : undefined}
                    renderMeta={isSearchMode ? renderSearchGridMeta : undefined}
                    emptyText={isSearchMode ? (searchSource.hasEnoughQuery ? t('folderContent.noSearchResults') : searchModeHelpText) : undefined}
                    resolveThumbnail={isSearchMode ? resolveSearchResult : undefined}
                    spaceId={isSearchMode || remoteStorage ? undefined : selectedSpace?.id}
                  />
                )}
              </div>
              {showSearchLoadMore && (
                <div data-selection-exclude="true" style={{ padding: 16, textAlign: 'center' }}>
                  <Button loading={searchSource.isSearching} onClick={searchSource.loadMore}>
                    {t(activeErrorMessage ? 'folderContent.retry' : 'folderContent.searchLoadMore')}
                  </Button>
                  {activeErrorMessage && <p role="alert">{t('folderContent.partialSearchFailed')} {activeErrorMessage}</p>}
                </div>
              )}
              {shouldShowLoadingOverlay && (
                <div
                  style={{
                    position: 'absolute',
                    inset: 0,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    background: 'var(--ant-color-bg-container, rgba(255, 255, 255, 0.52))',
                    pointerEvents: 'none',
                    zIndex: 3,
                  }}
                >
                  <Spin size="small" />
                </div>
              )}
            </div>
          )}
        </div>
        {previewFile && previewSpaceId !== undefined && (
          <FilePreview
            file={previewFile}
            spaceId={previewSpaceId}
            previous={previousPreviewFile}
            next={nextPreviewFile}
            onNavigate={openPreview}
            onClose={closePreview}
            onDownload={() => {
              if (searchPreviewFile) {
                void handleFileDownload(searchPreviewFile.spaceId, searchPreviewFile);
              } else {
                void handleBulkDownload([previewFile.path]);
              }
            }}
            location={searchPreviewFile ? {
              label: formatSearchContext(searchPreviewFile),
              onOpenFolder: () => openSearchResultLocation(searchPreviewFile),
            } : undefined}
          />
        )}
      </div>

      <BoxSelectionOverlay
        visible={isSelecting && selectionBox !== null}
        startX={selectionBox?.startX ?? 0}
        startY={selectionBox?.startY ?? 0}
        currentX={selectionBox?.currentX ?? 0}
        currentY={selectionBox?.currentY ?? 0}
        offsetX={overlayOffset.x}
        offsetY={overlayOffset.y}
      />

      {!previewFile && (
        <ExplorerStatusBar spaceName={selectedSpace?.space_name} storageKind={selectedSpace?.source_kind} path={selectedPath}
          search={isSearchMode ? searchSource.query.trim() : undefined}
          selection={isSearchMode ? [] : selectedFiles}
          onNavigate={handleNavigate}>
          {transferPanel}
        </ExplorerStatusBar>
      )}

      <RenameModal
        visible={canWriteFiles && modals.rename.visible}
        initialName={modals.rename.data.newName}
        onConfirm={handleRenameConfirm}
        onCancel={() => {
          suppressTapUntilRef.current = Date.now() + 700;
          closeModal('rename');
        }}
        onChange={(newName) => updateModalData('rename', { newName })}
      />

      <CreateFolderModal
        visible={canWriteFiles && modals.createFolder.visible}
        folderName={modals.createFolder.data.folderName}
        onConfirm={handleCreateFolderConfirm}
        onCancel={() => {
          suppressTapUntilRef.current = Date.now() + 700;
          closeModal('createFolder');
        }}
        onChange={(folderName) => updateModalData('createFolder', { folderName })}
      />

      <DestinationPickerModal
        visible={canWriteFiles && modals.destination.visible}
        mode={modals.destination.data.mode}
        sourceCount={modals.destination.data.sources.length}
        sources={modals.destination.data.sources}
        currentPath={selectedPath}
        currentSpace={selectedSpace}
        onConfirm={modals.destination.data.mode === 'move' ? handleMoveConfirm : handleCopyConfirm}
        onCancel={handleDestinationCancel}
      />

      <TrashModal
        open={canWriteFiles && isTrashModalOpen}
        spaceName={selectedSpace?.space_name}
        items={trashItems}
        selectedIds={selectedTrashIds}
        loading={isTrashLoading}
        processing={isTrashProcessing}
        onSelectionChange={(ids) => setSelectedTrashIds(ids)}
        onRestore={handleTrashRestoreConfirm}
        onDelete={handleTrashDeleteConfirm}
        onEmpty={handleTrashEmptyConfirm}
        onClose={handleCloseTrash}
      />

      <BottomSheet
        label={t('folderContent.selectedCount', { count: selectedItems.size })}
        open={showMobileSelectionBar && isMobileActionsOpen}
        onClose={() => setIsMobileActionsOpen(false)}
        snapPoints={[1]}
        initialSnapIndex={0}
      >
        <div style={{ padding: '8px 0 4px' }}>
          <div
            style={{
              padding: '0 12px 10px',
              fontSize: 13,
              fontWeight: 600,
              color: token.colorTextSecondary,
            }}
          >
            {t('folderContent.selectedCount', { count: selectedItems.size })}
            <Button style={{ float: 'right' }} size="small" icon={<CloseOutlined />}
              aria-label={t('browseMenu.closeActions')} onClick={() => setIsMobileActionsOpen(false)} />
          </div>
          <Menu
            selectable={false}
            items={[
              ...(selectedFavorite ? [{ ...selectedFavorite, onClick: () => {
                armToolbarInteractionGuard();
                setIsMobileActionsOpen(false);
                selectedFavorite.onClick();
              } }] : []),
              ...(shareSelected ? [{
                key: 'share',
                icon: <ShareAltOutlined aria-hidden />,
                label: t('downloadLink.create'),
                onClick: () => {
                  armToolbarInteractionGuard();
                  setIsMobileActionsOpen(false);
                  shareSelected();
                },
              }] : []),
              ...(canWriteFiles
                ? [{
                    key: 'copy',
                    icon: <CopyOutlined />,
                    label: t('folderContent.copy'),
                    onClick: () => {
                      armToolbarInteractionGuard();
                      setIsMobileActionsOpen(false);
                      openModal('destination', { mode: 'copy', sources: Array.from(selectedItems) });
                    },
                  }]
                : []),
              ...(canWriteFiles
                ? [{
                    key: 'move',
                    icon: moveActionIcon,
                    label: t('folderContent.move'),
                    onClick: () => {
                      armToolbarInteractionGuard();
                      setIsMobileActionsOpen(false);
                      openModal('destination', { mode: 'move', sources: Array.from(selectedItems) });
                    },
                  }]
                : []),
              ...(canWriteFiles && selectedItems.size === 1
                ? [{
                    key: 'rename',
                    icon: <EditOutlined />,
                    label: t('folderContent.rename'),
                    onClick: () => {
                      armToolbarInteractionGuard();
                      const path = Array.from(selectedItems)[0];
                      const record = sortedContent.find(item => item.path === path);
                      if (record) {
                        setIsMobileActionsOpen(false);
                        openModal('rename', { record, newName: record.name });
                      }
                    },
                  }]
                : []),
              ...(canWriteFiles
                ? [{
                    key: 'delete',
                    icon: <DeleteOutlined />,
                    label: t('folderContent.moveToTrash'),
                    danger: true,
                    onClick: () => {
                      armToolbarInteractionGuard();
                      setIsMobileActionsOpen(false);
                      handleBulkDelete(Array.from(selectedItems));
                    },
                  }]
                : []),
            ]}
          />
        </div>
      </BottomSheet>

      <UploadOverlay visible={canWriteFiles && isDragging} />
    </div>
  );
};

export default FolderContent;
