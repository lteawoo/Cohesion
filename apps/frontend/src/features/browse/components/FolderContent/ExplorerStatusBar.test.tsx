import '@/i18n';
import { render } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import ExplorerStatusBar from './ExplorerStatusBar';

it('reuses totals on unrelated renders and drops totals for mixed selections', () => {
  const readSize = vi.fn(() => 12);
  const file = { name: 'a', path: 'a', get size() { return readSize(); }, isDir: false, modTime: '' };
  const selection = [file];
  const props = { path: '', onNavigate: vi.fn(), children: null };
  const view = render(<ExplorerStatusBar {...props} selection={selection} />);
  view.rerender(<ExplorerStatusBar {...props} selection={selection} />);
  expect(readSize).toHaveBeenCalledTimes(1);
  expect(view.getByTestId('selection-info').textContent).toContain('12');
  view.rerender(<ExplorerStatusBar {...props} selection={[file, { ...file, isDir: true }]} />);
  expect(view.getByTestId('selection-info').textContent).toBe('파일 1개, 폴더 1개');
  expect(view.getByTestId('selection-info').textContent).not.toContain(' · ');
  view.rerender(<ExplorerStatusBar {...props} selection={[file, { ...file, name: 'b', path: 'b' }]} />);
  expect(view.getByTestId('selection-info').textContent).toContain('파일 2개 · 24');
  view.rerender(<ExplorerStatusBar {...props} selection={['a','b'].map(path => ({ ...file, path, isDir: true }))} />);
  expect(view.getByTestId('selection-info').textContent).toBe('폴더 2개');
});

it('keeps the current path and task button on the last line when selection changes', () => {
  const file = { name: 'video.mkv', path: 'album/video.mkv', size: 12, isDir: false, modTime: '' };
  const props = { spaceName: 'Library', path: 'album', onNavigate: vi.fn(), children: <button>Tasks</button> };
  const view = render(<ExplorerStatusBar {...props} selection={[file]} />);
  const selection = view.getByTestId('selection-info');
  expect(selection.textContent).toContain(file.name);
  expect(selection.nextElementSibling?.contains(view.getByRole('navigation'))).toBe(true);
  expect(selection.nextElementSibling?.contains(view.getByRole('button', { name: 'Tasks' }))).toBe(true);
  view.rerender(<ExplorerStatusBar {...props} selection={[]} />);
  expect(view.queryByTestId('selection-info')).toBeNull();
  expect(view.getByRole('navigation').textContent).toContain('album');
});
