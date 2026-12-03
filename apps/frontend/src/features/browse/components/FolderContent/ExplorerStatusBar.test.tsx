import { render } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import ExplorerStatusBar from './ExplorerStatusBar';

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
