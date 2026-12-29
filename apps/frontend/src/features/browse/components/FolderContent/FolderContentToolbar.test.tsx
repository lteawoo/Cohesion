import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ComponentProps } from 'react';
import { describe, expect, it, vi } from 'vitest';
import FolderContentToolbar from './FolderContentToolbar';

vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({ t: (key: string) => key }),
}));

const props: ComponentProps<typeof FolderContentToolbar> = {
  location: { name: 'Reference', parentPath: 'Workspace / Docs' },
  viewMode: 'grid',
  sortConfig: { sortBy: 'name', sortOrder: 'ascend' },
  canUpload: true,
  onUpload: vi.fn(),
  onViewModeChange: vi.fn(),
  onSortChange: vi.fn(),
};

describe('FolderContentToolbar', () => {
  it('shows the location and triggers the primary upload action', async () => {
    const user = userEvent.setup();
    const view = render(<FolderContentToolbar {...props} compact />);
    expect(view.getByRole('heading', { name: 'Reference' })).toBeTruthy();
    expect(view.getByText('Workspace / Docs')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'browseMenu.folderActions' })).toBeNull();
    await user.click(view.getByRole('button', { name: 'folderContentToolbar.upload' }));
    expect(props.onUpload).toHaveBeenCalledOnce();
  });

  it('opens file requests from the menu when the folder allows uploads', async () => {
    const user = userEvent.setup();
    const onFileRequest = vi.fn();
    const onCreateFolder = vi.fn();
    const view = render(<FolderContentToolbar {...props} onFileRequest={onFileRequest} onCreateFolder={onCreateFolder} />);
    await user.click(view.getByRole('button', { name: 'browseMenu.folderActions' }));
    await user.click(view.getByRole('menuitem', { name: 'browseMenu.createFolder' }));
    expect(onCreateFolder).toHaveBeenCalledOnce();

    await user.click(view.getByRole('button', { name: 'browseMenu.folderActions' }));
    await user.click(view.getByRole('menuitem', { name: 'fileRequest.manage' }));
    expect(onFileRequest).toHaveBeenCalledOnce();
  });

  it('keeps only independently allowed actions in the menu for a read-only folder', async () => {
    const user = userEvent.setup();
    const onFileRequest = vi.fn();
    const onManageLinks = vi.fn();
    const view = render(<FolderContentToolbar {...props} canUpload={false}
      location={{ ...props.location, readOnlyLabel: 'Read only' }}
      onFileRequest={onFileRequest} onManageLinks={onManageLinks} onCreateFolder={vi.fn()} />);
    expect(view.getByText('Read only')).toBeTruthy();
    expect(view.getByText('Workspace / Docs')).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Reference' })).toBeTruthy();
    expect(view.queryByRole('button', { name: 'folderContentToolbar.upload' })).toBeNull();
    await user.click(view.getByRole('button', { name: 'browseMenu.folderActions' }));
    expect(view.queryByRole('menuitem', { name: 'fileRequest.manage' })).toBeNull();
    expect(view.queryByRole('menuitem', { name: 'browseMenu.createFolder' })).toBeNull();
    const manageLinks = view.getByRole('menuitem', { name: 'downloadLink.manage' });
    expect(manageLinks.closest('[data-selection-exclude="true"]')).toBeTruthy();
    await user.click(manageLinks);
    expect(onManageLinks).toHaveBeenCalledOnce();
    expect(onFileRequest).not.toHaveBeenCalled();
  });
});
