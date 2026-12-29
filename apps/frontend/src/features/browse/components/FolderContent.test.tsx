import { MemoryRouter, useNavigate } from 'react-router';
import { act, render as renderComponent } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactElement, MouseEvent as ReactMouseEvent } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useTransferCenterStore } from '@/stores/transferCenterStore';
import { fetchFilePreview } from '@/api/filePreview';
import type { SearchFileResult } from '@/features/search/types';
import type { SortConfig } from '../types';
import FolderContent from './FolderContent';

const h = vi.hoisted(() => {
  const mockSetPath = vi.fn();
  const mockFetchSpaceContents = vi.fn();
  const mockClearTrashOpenRequest = vi.fn();
  const mockHandleBulkDownload = vi.fn();
  const mockHandleFileDownload = vi.fn();
  const mockHandleItemClick = vi.fn();
  const mockSetSelection = vi.fn();
  const mockClearSelection = vi.fn();
  const mockOpenSearchResult = vi.fn();
  const mockLoadMoreSearchResults = vi.fn();
  const mockCancelUpload = vi.fn();
  const mockDismissTransfer = vi.fn();
  const transferItems: Array<{ id: string; kind: 'upload' | 'archive'; name: string; status: string }> = [];
  const locationPathState = { pathname: '/browse' };
  const breakpointState = { lg: true };
  const selectedSpace = { id: 1, space_name: 'Workspace', can_write_files: false, source_kind: undefined as 'smb' | 'google_drive' | undefined };
  const contentItems = [
    {
      name: 'docs',
      path: '/docs',
      isDir: true,
      modTime: '2026-03-01T00:00:00.000Z',
      size: 0,
    },
    {
      name: 'report.pdf',
      path: '/report.pdf',
      isDir: false,
      modTime: '2026-03-01T00:00:00.000Z',
      size: 2048,
    },
  ];
  const storeState = {
    selectedPath: '/',
    selectedSpace,
    content: contentItems,
    isLoading: false,
    error: null as Error | null,
    setPath: mockSetPath,
    fetchSpaceContents: mockFetchSpaceContents,
    trashOpenRequest: null,
    clearTrashOpenRequest: mockClearTrashOpenRequest,
  };
  const useBrowseStoreMock = vi.fn((selector: (state: typeof storeState) => unknown) => selector(storeState));
  (useBrowseStoreMock as unknown as { getState: () => typeof storeState }).getState = () => storeState;
  const searchModeState = {
    query: '',
    results: [] as SearchFileResult[],
    errorMessage: null as string | null,
    isSearching: false,
    resultCount: 0,
    currentLimit: 80,
    hasMore: false,
    hasEnoughQuery: false,
    canLoadMore: false,
    loadMore: mockLoadMoreSearchResults,
    openResult: mockOpenSearchResult,
  };

  return {
    selectedItems: new Set<string>(),
    setFavorite: vi.fn().mockResolvedValue(undefined),
    isFavorite: vi.fn().mockReturnValue(false),
    mockSetPath,
    mockFetchSpaceContents,
    mockHandleBulkDownload,
    mockHandleFileDownload,
    mockHandleItemClick,
    mockSetSelection,
    mockClearSelection,
    mockOpenSearchResult,
    mockLoadMoreSearchResults,
    mockCancelUpload,
    mockDismissTransfer,
    transferItems,
    locationPathState,
    breakpointState,
    selectedSpace,
    contentItems,
    storeState,
    useBrowseStoreMock,
    searchModeState,
  };
});

vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

function render(element: ReactElement) {
  return renderComponent(element, {
    wrapper: ({ children }) => <MemoryRouter initialEntries={[h.locationPathState.pathname]}>{children}</MemoryRouter>,
  });
}

vi.mock('antd', async () => {
  const actual = await vi.importActual<Record<string, unknown>>('antd');
  return {
    ...actual,
    App: {
      useApp: () => ({
        message: {
          error: vi.fn(),
        },
      }),
    },
    Grid: {
      useBreakpoint: () => h.breakpointState,
    },
    theme: {
      useToken: () => ({ token: {} }),
    },
  };
});

vi.mock('@/stores/browseStore', () => ({
  useBrowseStore: h.useBrowseStoreMock,
}));

vi.mock('@/features/favorites/useFavorites', () => ({
  useFavorites: () => ({ ready: true, isFavorite: h.isFavorite, setFavorite: h.setFavorite }),
}));

vi.mock('@/api/filePreview', () => ({ fetchFilePreview: vi.fn() }));

vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({
    user: {
      id: 1,
      permissions: ['file.write'],
    },
  }),
}));

vi.mock('../hooks/useFileSelection', () => ({
  useFileSelection: () => ({
    selectedItems: h.selectedItems,
    handleItemClick: h.mockHandleItemClick,
    setSelection: h.mockSetSelection,
    clearSelection: h.mockClearSelection,
  }),
}));

vi.mock('../hooks/useFileOperations', () => ({
  useFileOperations: () => ({
    handleRename: vi.fn(),
    handleCreateFolder: vi.fn(),
    handleDelete: vi.fn(),
    handleBulkDelete: vi.fn(),
    fetchTrashItems: vi.fn(),
    handleTrashRestore: vi.fn(),
    handleTrashDelete: vi.fn(),
    handleTrashEmpty: vi.fn(),
    handleMove: vi.fn(),
    handleCopy: vi.fn(),
    handleBulkDownload: h.mockHandleBulkDownload,
    handleFileDownload: h.mockHandleFileDownload,
    handleFileUpload: vi.fn(),
    transfers: h.transferItems,
    cancelUpload: h.mockCancelUpload,
    dismissTransfer: h.mockDismissTransfer,
  }),
}));

vi.mock('../hooks/useDragAndDrop', () => ({
  useDragAndDrop: () => ({
    isDragging: false,
    dragOverFolder: null,
    handleItemDragStart: vi.fn(),
    handleItemDragEnd: vi.fn(),
    handleFolderDragOver: vi.fn(),
    handleFolderDragLeave: vi.fn(),
    handleFolderDrop: vi.fn(),
    handleDragEnter: vi.fn(),
    handleDragLeave: vi.fn(),
    handleDragOver: vi.fn(),
    handleDrop: vi.fn(),
  }),
}));

vi.mock('../hooks/useContextMenu', () => ({
  useContextMenu: () => ({
    handleContextMenu: vi.fn(),
    handleEmptyAreaContextMenu: vi.fn(),
  }),
}));

vi.mock('../hooks/useBoxSelection', () => ({
  useBoxSelection: () => ({
    isSelecting: false,
    selectionBox: null,
    wasRecentlySelecting: false,
  }),
}));

vi.mock('../hooks/useModalManager', () => ({
  useModalManager: () => ({
    modals: {
      destination: { visible: false, data: { mode: 'copy', sources: [] } },
      rename: { visible: false, data: { record: null, newName: '' } },
      createFolder: { visible: false, data: { folderName: '' } },
    },
    openModal: vi.fn(),
    closeModal: vi.fn(),
    updateModalData: vi.fn(),
  }),
}));

vi.mock('../hooks/useBrowseHistoryNavigation', () => ({
  useBrowseHistoryNavigation: () => ({
    canGoBack: false,
    canGoForward: false,
    goBack: vi.fn(),
    goForward: vi.fn(),
  }),
}));

vi.mock('@/features/search/hooks/useSearchExplorerSource', () => ({
  useSearchExplorerSource: () => h.searchModeState,
}));

vi.mock('../hooks/useTrashModalManager', () => ({
  useTrashModalManager: () => ({
    isTrashModalOpen: false,
    trashItems: [],
    selectedTrashIds: [],
    isTrashLoading: false,
    isTrashProcessing: false,
    setSelectedTrashIds: vi.fn(),
    handleCloseTrash: vi.fn(),
    handleTrashRestoreConfirm: vi.fn(),
    handleTrashDeleteConfirm: vi.fn(),
    handleTrashEmptyConfirm: vi.fn(),
  }),
}));

vi.mock('./FolderContent/FolderContentToolbar', () => ({
  FolderToolbarLocation: () => null,
  default: ({ canUpload, location, onSortChange }: {
    canUpload: boolean;
    location: { name: string; parentPath: string };
    onSortChange: (sort: SortConfig) => void;
  }) => (
    <div data-testid="toolbar" data-upload={canUpload} data-folder={location.name} data-parent={location.parentPath}>
      <button onClick={() => onSortChange({ sortBy: 'name', sortOrder: 'descend' })}>Sort descending</button>
    </div>
  ),
}));

vi.mock('./FolderContent/FolderContentTable', () => ({
  default: ({ dataSource, onItemClick, onItemDoubleClick, onItemTouchStart, onItemTouchEnd, onItemTouchCancel }: {
    dataSource: Array<{ path: string; name: string }>;
    onItemClick: (event: ReactMouseEvent<HTMLElement>, record: { path: string; name: string }, index: number) => void;
    onItemDoubleClick: (path: string) => void;
    onItemTouchStart?: (record: { path: string; name: string }, index: number) => void;
    onItemTouchEnd?: () => void;
    onItemTouchCancel?: () => void;
  }) => (
    <div>
      {dataSource.map((item, index) => (
        <button
          key={item.path}
          type="button"
          data-explorer-item={item.path}
          onClick={(event) => onItemClick(event, item, index)}
          onDoubleClick={() => onItemDoubleClick(item.path)}
          onTouchStart={() => onItemTouchStart?.(item, index)}
          onTouchEnd={() => onItemTouchEnd?.()}
          onTouchCancel={() => onItemTouchCancel?.()}
        >
          {item.name}
        </button>
      ))}
    </div>
  ),
}));

vi.mock('./FolderContent/FolderContentGrid', () => ({
  default: ({ dataSource, onItemClick, onItemDoubleClick, onItemTouchStart, onItemTouchEnd, onItemTouchCancel }: {
    dataSource: Array<{ path: string; name: string }>;
    onItemClick: (event: ReactMouseEvent<HTMLElement>, record: { path: string; name: string }, index: number) => void;
    onItemDoubleClick: (path: string) => void;
    onItemTouchStart?: (record: { path: string; name: string }, index: number) => void;
    onItemTouchEnd?: () => void;
    onItemTouchCancel?: () => void;
  }) => (
    <div>
      {dataSource.map((item, index) => (
        <button
          key={item.path}
          type="button"
          data-explorer-item={item.path}
          onClick={(event) => onItemClick(event, item, index)}
          onDoubleClick={() => onItemDoubleClick(item.path)}
          onTouchStart={() => onItemTouchStart?.(item, index)}
          onTouchEnd={() => onItemTouchEnd?.()}
          onTouchCancel={() => onItemTouchCancel?.()}
        >
          {item.name}
        </button>
      ))}
    </div>
  ),
}));

vi.mock('./DestinationPickerModal', () => ({
  default: () => null,
}));

vi.mock('./FolderContent/RenameModal', () => ({
  default: () => null,
}));

vi.mock('./FolderContent/CreateFolderModal', () => ({
  default: () => null,
}));

vi.mock('./FolderContent/TrashModal', () => ({
  default: () => null,
}));

vi.mock('./FolderContent/UploadOverlay', () => ({
  default: () => null,
}));

vi.mock('./FolderContent/BoxSelectionOverlay', () => ({
  default: () => null,
}));

vi.mock('@/components/common/BottomSheet', () => ({
  default: () => null,
}));

function setTouchSupport(enabled: boolean) {
  Object.defineProperty(navigator, 'maxTouchPoints', {
    configurable: true,
    value: enabled ? 2 : 0,
  });
}

function setMobileLayout(enabled: boolean) {
  h.breakpointState.lg = !enabled;
}

const searchFile: SearchFileResult = {
  spaceId: 7,
  spaceName: 'Archive',
  path: 'docs/report.pdf',
  parentPath: 'docs',
  name: 'report.pdf',
  isDir: false,
  size: 2048,
  modTime: '2026-03-01T00:00:00.000Z',
};

function setSearchResults(results: SearchFileResult[]) {
  h.locationPathState.pathname = '/search';
  h.searchModeState.query = 'report';
  h.searchModeState.hasEnoughQuery = true;
  h.searchModeState.resultCount = results.length;
  h.searchModeState.results = results;
}

function dispatchTouchEvent(
  element: Element,
  type: 'touchstart' | 'touchend' | 'touchcancel',
  touches: Array<{ clientX: number; clientY: number }>
) {
  const event = new Event(type, { bubbles: true, cancelable: true }) as Event & {
    touches: Array<{ clientX: number; clientY: number }>;
    changedTouches: Array<{ clientX: number; clientY: number }>;
  };
  Object.defineProperty(event, 'touches', { configurable: true, value: touches });
  Object.defineProperty(event, 'changedTouches', { configurable: true, value: touches });
  element.dispatchEvent(event);
}

describe('FolderContent activation behavior', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    h.selectedItems.clear();
    h.transferItems.length = 0;
    useTransferCenterStore.getState().reset();
    h.selectedSpace.can_write_files = false;
    h.selectedSpace.source_kind = undefined;
    h.storeState.selectedSpace = h.selectedSpace;
    h.storeState.selectedPath = '/';
    h.storeState.content = h.contentItems;
    h.storeState.error = null;
    h.storeState.isLoading = false;
    h.locationPathState.pathname = '/browse';
    h.searchModeState.query = '';
    h.searchModeState.results = [];
    h.searchModeState.errorMessage = null;
    h.searchModeState.isSearching = false;
    h.searchModeState.resultCount = 0;
    h.searchModeState.currentLimit = 80;
    h.searchModeState.hasMore = false;
    h.searchModeState.hasEnoughQuery = false;
    h.searchModeState.canLoadMore = false;
    vi.mocked(fetchFilePreview).mockResolvedValue({ kind: 'unsupported' });
    if (typeof HTMLDialogElement.prototype.showModal !== 'function') {
      Object.defineProperties(HTMLDialogElement.prototype, {
        showModal: { configurable: true, value(this: HTMLDialogElement) { this.open = true; } },
        close: { configurable: true, value(this: HTMLDialogElement) { this.open = false; } },
      });
    }
    setMobileLayout(false);
    setTouchSupport(false);
  });

  it('provides the space name at its root and the folder name with ancestors below it', () => {
    const view = render(<FolderContent />);
    const toolbar = view.getByTestId('toolbar');
    expect(toolbar.getAttribute('data-folder')).toBe('Workspace');
    expect(toolbar.getAttribute('data-parent')).toBe('');

    h.storeState.selectedPath = '/docs/reference';
    view.rerender(<FolderContent />);
    expect(toolbar.getAttribute('data-folder')).toBe('reference');
    expect(toolbar.getAttribute('data-parent')).toBe('Workspace / docs');
  });

  it('enables writes only for the selected space and removes the file picker on revocation', () => {
    const view = render(<FolderContent />);
    expect(view.getByTestId('toolbar').getAttribute('data-upload')).toBe('false');
    expect(view.container.querySelector('input[type=file]')).toBeNull();
    h.selectedSpace.can_write_files = true;
    view.rerender(<FolderContent />);
    expect(view.getByTestId('toolbar').getAttribute('data-upload')).toBe('true');
    expect(view.container.querySelector('input[type=file]')).toBeTruthy();
    h.selectedSpace.can_write_files = false;
    view.rerender(<FolderContent />);
    expect(view.container.querySelector('input[type=file]')).toBeNull();
  });

  it('keeps the transfer center available in an empty destination', () => {
    h.storeState.content = [];
    useTransferCenterStore.getState().upsertTransfer({
      kind: 'upload', id: 'resumable', name: 'large.bin', status: 'failed', loaded: 4, total: 9, progressPercent: 44,
      resume: { sessionId: 'existing', targetPath: '', lastModified: 123 },
    });
    const { getByTestId } = render(<FolderContent />);
    expect(getByTestId('transfer-center-trigger')).toBeTruthy();
  });

  it('opens folder path on desktop double click', async () => {
    const user = userEvent.setup();
    const { getByRole } = render(<FolderContent />);

    await user.dblClick(getByRole('button', { name: 'docs' }));

    expect(h.mockSetPath).toHaveBeenCalledWith('/docs', h.selectedSpace);
    expect(h.mockHandleBulkDownload).not.toHaveBeenCalledWith(['/docs']);
  });

  it('allows a read-only member to pin and unpin a selected folder', async () => {
    h.selectedItems.add('/docs');
    const user = userEvent.setup();
    const view = render(<FolderContent />);
    await user.click(view.getByRole('button', { name: 'favorites.add' }));
    expect(h.setFavorite).toHaveBeenCalledWith(1, 'docs', true);
    h.isFavorite.mockReturnValue(true);
    view.rerender(<FolderContent />);
    await user.click(view.getByRole('button', { name: 'favorites.remove' }));
    expect(h.setFavorite).toHaveBeenCalledWith(1, 'docs', false);
    h.isFavorite.mockReturnValue(false);
  });

  it.each([false, true])('toggles with Space and opens with Enter (mobile=%s)', async (mobile: boolean) => {
    setMobileLayout(mobile);
    const user = userEvent.setup();
    h.selectedItems.add('/docs');
    const view = render(<FolderContent />);
    const file = view.getByRole('button', { name: 'report.pdf' });
    file.focus();
    await user.keyboard(' ');
    expect(h.mockSetSelection).toHaveBeenCalledWith(new Set(['/docs', '/report.pdf']));
    expect(view.queryByRole('heading', { name: 'report.pdf' })).toBeNull();
    await user.keyboard('{Enter}');
    expect(view.getByRole('heading', { name: 'report.pdf' })).toBeTruthy();
  });

  it.each([false, true])('opens one selection from the toolbar (mobile=%s)', async (mobile: boolean) => {
    setMobileLayout(mobile);
    const user = userEvent.setup();
    h.selectedItems.add('/docs');
    const view = render(<FolderContent />);
    await user.click(view.getByRole('button', { name: 'browseMenu.open' }));
    expect(h.mockSetPath).toHaveBeenCalledWith('/docs', h.selectedSpace);
    h.selectedItems = new Set(['/docs', '/report.pdf']);
    view.rerender(<FolderContent />);
    expect(view.queryByRole('button', { name: 'browseMenu.open' })).toBeNull();
    h.selectedItems = new Set(['/report.pdf']);
    view.rerender(<FolderContent />);
    await user.click(view.getByRole('button', { name: 'browseMenu.open' }));
    expect(view.getByRole('heading', { name: 'report.pdf' })).toBeTruthy();
  });

  it('previews a file on desktop double click and downloads only through the download button', async () => {
    const user = userEvent.setup();
    const { getByRole, findByText } = render(<FolderContent />);

    await user.dblClick(getByRole('button', { name: 'report.pdf' }));

    expect(getByRole('dialog', { name: 'report.pdf' })).toBeTruthy();
    expect(await findByText('filePreview.unsupported')).toBeTruthy();
    expect(document.querySelector('[data-testid="folder-content-scroll"]')?.hasAttribute('hidden')).toBe(true);
    expect(h.mockHandleBulkDownload).not.toHaveBeenCalled();
    await user.click(getByRole('button', { name: 'folderContent.download' }));
    expect(h.mockHandleBulkDownload).toHaveBeenCalledWith(['/report.pdf']);
  });

  it('restores the list and reopens the last viewed file with browser history', async () => {
    const user = userEvent.setup();
    function HistoryControls() {
      const navigate = useNavigate();
      return <>
        <button onClick={() => navigate(-1)}>browser back</button>
        <button onClick={() => navigate(1)}>browser forward</button>
      </>;
    }

    const view = render(<><HistoryControls /><FolderContent /></>);
    const scroll = view.getByTestId('folder-content-scroll');
    scroll.scrollTop = 300;
    const opener = view.getByRole('button', { name: 'report.pdf' });
    await user.dblClick(opener);
    await user.click(view.getByRole('button', { name: 'browser back' }));
    expect(view.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(opener);
    expect(scroll.scrollTop).toBe(300);
    await user.click(view.getByRole('button', { name: 'browser forward' }));
    expect(view.getByRole('dialog', { name: 'report.pdf' })).toBeTruthy();
    await user.click(view.getByRole('button', { name: 'filePreview.close' }));
    expect(document.activeElement).toBe(opener);
  });

  it('opens folder path on mobile single tap', async () => {
    setMobileLayout(true);
    const user = userEvent.setup();
    const { getByRole } = render(<FolderContent />);

    await user.click(getByRole('button', { name: 'docs' }));

    expect(h.mockSetPath).toHaveBeenCalledWith('/docs', h.selectedSpace);
  });

  it.each(['smb', 'google_drive'] as const)('downloads an external %s file on mobile tap', async (source: 'smb' | 'google_drive') => {
    setMobileLayout(true);
    h.selectedSpace.source_kind = source;
    const user = userEvent.setup();
    const view = render(<FolderContent />);

    await user.click(view.getByRole('button', { name: 'report.pdf' }));

    expect(h.mockHandleBulkDownload).toHaveBeenCalledWith(['/report.pdf']);
    expect(view.queryByRole('dialog', { name: 'report.pdf' })).toBeNull();
  });

  it('opens a fullscreen preview on mobile and restores the file and scrollbar on close', async () => {
    setMobileLayout(true);
    const user = userEvent.setup();
    const { getByRole, queryByRole, getByTestId } = render(<FolderContent />);
    const file = getByRole('button', { name: 'report.pdf' });
    const scroll = getByTestId('folder-content-scroll');
    scroll.scrollTop = 420;

    await user.click(file);
    expect(getByRole('dialog', { name: 'report.pdf' })).toBeTruthy();
    const close = getByRole('button', { name: 'filePreview.close' });
    expect(document.activeElement).toBe(close);
    scroll.scrollTop = 8;
    await user.click(close);

    expect(queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(file);
    expect(scroll.scrollTop).toBe(420);
    expect(h.mockSetSelection).not.toHaveBeenCalled();
    expect(h.mockHandleBulkDownload).not.toHaveBeenCalled();
  });

  it('returns to the folder after repeated mobile activation before the viewer is mounted', async () => {
    setMobileLayout(true);
    const user = userEvent.setup();
    const view = render(<FolderContent />);
    const file = view.getByRole('button', { name: 'report.pdf' });
    act(() => {
      file.click();
      file.click();
      file.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
    });
    expect(view.getByRole('dialog')).toBeTruthy();
    await user.click(view.getByRole('button', { name: 'filePreview.close' }));
    expect(view.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(file);
  });

  it('navigates in the current sort order and skips folders', async () => {
    h.storeState.content = [
      ...h.contentItems,
      { ...h.contentItems[1], path: '/a.txt', name: 'a.txt' },
      { ...h.contentItems[1], path: '/z.txt', name: 'z.txt' },
    ];
    const user = userEvent.setup();
    const { getByRole, queryByRole } = render(<FolderContent />);
    const opener = getByRole('button', { name: 'report.pdf' });

    await user.click(getByRole('button', { name: 'Sort descending' }));
    await user.dblClick(opener);
    h.mockClearSelection.mockClear();
    await user.click(getByRole('button', { name: 'filePreview.previous' }));
    expect(getByRole('region', { name: 'z.txt' })).toBeTruthy();
    expect(getByRole('button', { name: 'filePreview.previous' }).getAttribute('aria-disabled')).toBe('true');
    await user.click(getByRole('button', { name: 'filePreview.next' }));
    await user.click(getByRole('button', { name: 'filePreview.next' }));
    expect(getByRole('region', { name: 'a.txt' })).toBeTruthy();
    const next = getByRole('button', { name: 'filePreview.next' });
    expect(next.getAttribute('aria-disabled')).toBe('true');
    expect(document.activeElement).toBe(next);
    await user.keyboard('{Escape}');
    expect(queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(opener);
    expect(h.mockClearSelection).not.toHaveBeenCalled();
  });

  it('closes when the current file disappears or the space changes', async () => {
    const user = userEvent.setup();
    const view = render(<FolderContent />);
    await user.dblClick(view.getByRole('button', { name: 'report.pdf' }));
    expect(view.getByRole('dialog', { name: 'report.pdf' })).toBeTruthy();

    h.storeState.content = [h.contentItems[0]];
    view.rerender(<FolderContent />);
    expect(view.queryByRole('dialog')).toBeNull();
    h.storeState.content = h.contentItems;
    view.rerender(<FolderContent />);
    expect(view.queryByRole('dialog')).toBeNull();

    await user.dblClick(view.getByRole('button', { name: 'report.pdf' }));
    h.storeState.selectedSpace = { ...h.selectedSpace, id: 2 };
    view.rerender(<FolderContent />);
    expect(view.queryByRole('dialog')).toBeNull();
  });

  it('does not auto-download on single click in touch-capable desktop layout', async () => {
    setTouchSupport(true);
    const user = userEvent.setup();
    const { getByRole } = render(<FolderContent />);

    await user.click(getByRole('button', { name: 'report.pdf' }));

    expect(h.mockHandleItemClick).toHaveBeenCalledTimes(1);
    expect(h.mockHandleBulkDownload).not.toHaveBeenCalled();
  });

  it('previews a file on touch double tap in touch-capable desktop layout', async () => {
    setTouchSupport(true);
    const { getByRole } = render(<FolderContent />);
    const item = getByRole('button', { name: 'report.pdf' });

    await act(async () => {
      dispatchTouchEvent(item, 'touchstart', [{ clientX: 20, clientY: 30 }]);
      dispatchTouchEvent(item, 'touchend', []);
      item.click();

      dispatchTouchEvent(item, 'touchstart', [{ clientX: 20, clientY: 30 }]);
      dispatchTouchEvent(item, 'touchend', []);
      item.click();
    });

    expect(getByRole('dialog', { name: 'report.pdf' })).toBeTruthy();
    expect(h.mockHandleBulkDownload).not.toHaveBeenCalled();
  });

  it('opens folder path on touch double tap in touch-capable desktop layout', () => {
    setTouchSupport(true);
    const { getByRole } = render(<FolderContent />);
    const item = getByRole('button', { name: 'docs' });

    dispatchTouchEvent(item, 'touchstart', [{ clientX: 18, clientY: 26 }]);
    dispatchTouchEvent(item, 'touchend', []);
    item.click();

    dispatchTouchEvent(item, 'touchstart', [{ clientX: 18, clientY: 26 }]);
    dispatchTouchEvent(item, 'touchend', []);
    item.click();

    expect(h.mockSetPath).toHaveBeenCalledTimes(1);
    expect(h.mockSetPath).toHaveBeenCalledWith('/docs', h.selectedSpace);
  });

  it('does not duplicate activation when native double click follows touch fallback', async () => {
    setTouchSupport(true);
    const { getByRole } = render(<FolderContent />);
    const item = getByRole('button', { name: 'report.pdf' });

    await act(async () => {
      dispatchTouchEvent(item, 'touchstart', [{ clientX: 20, clientY: 30 }]);
      dispatchTouchEvent(item, 'touchend', []);
      item.click();

      dispatchTouchEvent(item, 'touchstart', [{ clientX: 20, clientY: 30 }]);
      dispatchTouchEvent(item, 'touchend', []);
      item.click();

      item.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
    });

    expect(fetchFilePreview).toHaveBeenCalledTimes(1);
  });

  it('keeps long-press selection precedence in mobile layout', () => {
    setMobileLayout(true);
    vi.useFakeTimers();
    try {
      const { getByRole, queryByRole } = render(<FolderContent />);
      const item = getByRole('button', { name: 'report.pdf' });

      dispatchTouchEvent(item, 'touchstart', [{ clientX: 20, clientY: 30 }]);
      vi.advanceTimersByTime(420);
      dispatchTouchEvent(item, 'touchend', []);
      item.click();

      expect(h.mockSetSelection).toHaveBeenCalledWith(new Set(['/report.pdf']));
      expect(h.mockHandleBulkDownload).not.toHaveBeenCalled();
      expect(queryByRole('dialog')).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('opens the search folder itself without requesting a preview', async () => {
    const folder = { ...searchFile, isDir: true, path: 'docs/reports', name: 'reports' };
    setSearchResults([folder]);
    const user = userEvent.setup();
    const { getByRole } = render(<FolderContent />);

    await user.click(getByRole('button', { name: 'reports' }));

    expect(h.mockOpenSearchResult).toHaveBeenCalledWith(folder);
    expect(h.mockHandleBulkDownload).not.toHaveBeenCalled();
    expect(h.mockSetPath).not.toHaveBeenCalled();
    expect(fetchFilePreview).not.toHaveBeenCalled();
  });

  it('previews same-path search files by space and restores the initial result after keyboard navigation', async () => {
    const otherSpaceFile = { ...searchFile, spaceId: 8, spaceName: 'Library' };
    setSearchResults([searchFile, otherSpaceFile]);
    h.searchModeState.currentLimit = 160;
    h.searchModeState.hasMore = true;
    h.searchModeState.canLoadMore = true;
    vi.mocked(fetchFilePreview)
      .mockResolvedValueOnce({ kind: 'text', text: 'Archive result' })
      .mockResolvedValueOnce({ kind: 'unsupported' });
    const user = userEvent.setup();
    const view = render(<FolderContent />);
    const [opener] = view.getAllByRole('button', { name: 'report.pdf' });
    const scroll = view.getByTestId('folder-content-scroll');
    scroll.scrollTop = 420;

    opener.focus();
    await user.keyboard('{Enter}');
    expect(view.getByRole('dialog', { name: 'report.pdf' })).toBeTruthy();
    expect(await view.findByText('Archive result')).toBeTruthy();
    expect(view.getByText('Archive / docs')).toBeTruthy();
    expect(fetchFilePreview).toHaveBeenNthCalledWith(1, 7, 'docs/report.pdf', expect.any(AbortSignal));

    await user.keyboard('{ArrowRight}');
    expect(await view.findByText('filePreview.unsupported')).toBeTruthy();
    expect(view.getByText('Library / docs')).toBeTruthy();
    expect(fetchFilePreview).toHaveBeenNthCalledWith(2, 8, 'docs/report.pdf', expect.any(AbortSignal));
    expect(view.queryByText('Archive result')).toBeNull();

    await user.click(view.getByRole('button', { name: 'folderContent.download' }));
    expect(h.mockHandleFileDownload).toHaveBeenCalledWith(8, otherSpaceFile);
    expect(h.mockHandleBulkDownload).not.toHaveBeenCalled();
    scroll.scrollTop = 8;
    await user.keyboard('{Escape}');

    expect(view.queryByRole('dialog')).toBeNull();
    expect(view.getAllByRole('button', { name: 'report.pdf' })).toHaveLength(2);
    expect(view.getByRole('button', { name: 'folderContent.searchLoadMore' })).toBeTruthy();
    expect(document.activeElement).toBe(opener);
    expect(scroll.scrollTop).toBe(420);
    expect(h.mockOpenSearchResult).not.toHaveBeenCalled();
  });

  it('offers a separate folder location action in the mobile search preview', async () => {
    setMobileLayout(true);
    setSearchResults([searchFile]);
    const user = userEvent.setup();
    const view = render(<FolderContent />);
    const opener = view.getByRole('button', { name: 'report.pdf' });

    await user.click(opener);
    const dialog = view.getByRole('dialog', { name: 'report.pdf' });
    expect(h.mockOpenSearchResult).not.toHaveBeenCalled();
    await user.click(view.getByRole('button', { name: 'filePreview.openFolderLocation' }));
    expect(h.mockOpenSearchResult).toHaveBeenCalledWith(searchFile);

    act(() => { dialog.dispatchEvent(new Event('cancel', { cancelable: true })); });
    expect(view.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(opener);
  });

  it('closes the preview when the active search query changes even if the same result appears', async () => {
    setSearchResults([searchFile]);
    const user = userEvent.setup();
    const view = render(<FolderContent />);
    await user.click(view.getByRole('button', { name: 'report.pdf' }));
    expect(view.getByRole('dialog', { name: 'report.pdf' })).toBeTruthy();

    h.searchModeState.query = 'report.pdf';
    view.rerender(<FolderContent />);
    expect(view.queryByRole('dialog')).toBeNull();
    expect(fetchFilePreview).toHaveBeenCalledTimes(1);
  });

  it('shows search summary and load-more action in search mode', async () => {
    setSearchResults([searchFile]);
    h.searchModeState.currentLimit = 80;
    h.searchModeState.hasMore = true;
    h.searchModeState.canLoadMore = true;
    const user = userEvent.setup();

    const { getByText, getByRole } = render(<FolderContent />);

    expect(getByText('folderContent.searchSummary')).toBeTruthy();
    await user.click(getByRole('button', { name: 'folderContent.searchLoadMore' }));

    expect(h.mockLoadMoreSearchResults).toHaveBeenCalledTimes(1);
  });

  it('renders floating transfer center for active transfers', () => {
    useTransferCenterStore.getState().upsertTransfer({
      id: 'archive-1',
      kind: 'archive',
      name: 'docs.zip',
      status: 'running',
    });

    const { getByTestId, getByText } = render(<FolderContent />);

    expect(getByTestId('transfer-center-trigger')).toBeTruthy();
    expect(getByTestId('transfer-center-panel')).toBeTruthy();
    expect(getByText('docs.zip')).toBeTruthy();
  });

  it('renders aligned guidance for full browse permission failures', () => {
    const expectedMessage = 'browseApi.permissionDeniedReason directorySetup.validation.permissionDeniedHint';
    h.storeState.content = [];
    h.storeState.error = new Error(expectedMessage);

    const { getByText, getByRole } = render(<FolderContent />);

    expect(getByText(expectedMessage)).toBeTruthy();
    expect(getByRole('button', { name: 'folderContent.retry' })).toBeTruthy();
    expect(document.body.textContent).not.toContain('Permission denied');
  });

  it('renders aligned guidance for inline browse permission failures', () => {
    const expectedMessage = 'browseApi.permissionDeniedReason directorySetup.validation.permissionDeniedHint';
    h.storeState.error = new Error(expectedMessage);

    const { getByText, getByRole } = render(<FolderContent />);

    expect(getByText('folderContent.latestFolderLoadFailed')).toBeTruthy();
    expect(getByText(expectedMessage)).toBeTruthy();
    expect(getByRole('button', { name: 'folderContent.retryShort' })).toBeTruthy();
    expect(document.body.textContent).not.toContain('Permission denied');
  });
});
