import { render, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { it, expect, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import Storage from './Storage';

vi.mock('@/features/auth/useAuth', () => ({
  useAuth: () => ({ user: { id: 123, permissions: ['file.read', 'space.read', 'file.write'] } }),
}));
vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', async (original) => ({
  ...(await original<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'ko' } }),
}));
vi.mock('@/stores/browseStore', () => ({ useBrowseStore: {} }));
const library = vi.hoisted(() => ({
  spaces: [
    { id: 1, space_name: 'Library', can_write_files: true },
    { id: 2, space_name: 'Archive', can_write_files: true },
  ],
}));
vi.mock('@/stores/spaceStore', () => ({
  useSpaceStore: (select: (state: typeof library) => unknown) => select(library),
}));

async function setupStorage(fileCount: number) {
  const report = {
    at: new Date(),
    skipped: 0,
    spaces: library.spaces.map((s) => ({
      id: s.id,
      history: [],
      usage: { spaceName: s.space_name, usedBytes: 100, trashBytes: 0 },
    })),
    files: Array.from({ length: fileCount }, (_, i) => ({
      spaceId: i === 0 ? 1 : 2,
      group: 1,
      keep: i === 0,
      protected: i === 1,
      path: 'file-' + i,
      modified: new Date(),
      size: 10,
    })),
  };
  vi.mocked(apiFetch).mockImplementation(async () =>
    Response.json({ id: 'test', state: 'ready', report }),
  );
  const view = render(
    <MemoryRouter>
      <Storage />
    </MemoryRouter>,
  );
  const user = userEvent.setup();
  const root = await view.findByText('Library', { selector: '.si-map span' });
  const duplicates = () => user.click(view.container.querySelector('nav button:nth-child(2)')!);
  return { user, view, root, duplicates };
}

it('shows the other space for comparison and returns to the root', async () => {
  const { user, view, root, duplicates } = await setupStorage(3);
  await user.click(root);
  await duplicates();
  expect(view.getByText('file-1')).toBeTruthy();
  expect(view.queryAllByRole('checkbox')).toHaveLength(0);
  await user.click(view.container.querySelector('nav button')!);
  await user.click(view.container.querySelector('.si-crumb button')!);
  expect(view.container.querySelector('.si-crumb')).toBeNull();
});

it('suggests only visible writable copies on the first page', async () => {
  const { user, view, duplicates } = await setupStorage(55);
  await duplicates();
  await user.click(view.getByText('storage.recommend'));
  expect(view.getAllByRole('checkbox', { checked: true })).toHaveLength(48);
  expect(view.queryByText('file-50')).toBeNull();
});

it('clears selection on keeper change and disables suggestions for collapsed groups', async () => {
  const { user, view, duplicates } = await setupStorage(3);
  await duplicates();
  await user.click(view.getByText('storage.recommend'));
  expect(view.getAllByRole('checkbox', { checked: true })).toHaveLength(1);
  const row = view.container.querySelectorAll<HTMLElement>('.storage-file')[2];
  await user.click(within(row).getByRole('button', { name: 'storage.setKeeper file-2' }));
  expect(view.queryAllByRole('checkbox', { checked: true })).toHaveLength(0);
  const rows = view.container.querySelectorAll('.storage-file');
  expect(rows[2].querySelector('.storage-file-lock')).toBeTruthy();
  expect(rows[0].querySelector('input')).toBeTruthy();
  await user.click(view.container.querySelector('.storage-duplicate-group h3 button')!);
  expect(view.queryAllByRole('checkbox')).toHaveLength(0);
  expect(view.getByText('storage.recommend').closest('button')?.disabled).toBe(true);
});
