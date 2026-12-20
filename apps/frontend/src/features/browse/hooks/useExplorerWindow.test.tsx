import { useRef } from 'react';
import { act, render } from '@testing-library/react';
import { expect, it } from 'vitest';
import { useExplorerWindow } from './useExplorerWindow';

const files = Array.from({ length: 401 }, (_, i) => ({
  path: String(i), name: String(i), isDir: false, size: 0, modTime: '',
}));

function List({ rows }: { rows: typeof files }) {
  const viewport = useRef<HTMLDivElement>(null);
  const elements = useRef(new Map<string, HTMLElement>());
  const windowed = useExplorerWindow(rows, 'table', 'search', viewport, elements);
  return (
    <div ref={viewport}>
      <div {...windowed.container}>
        {windowed.visible.map(item => (
          <button key={item.path} data-explorer-item={item.path} ref={element => {
            if (element) elements.current.set(item.path, element);
            else elements.current.delete(item.path);
          }}>{item.name}</button>
        ))}
      </div>
    </div>
  );
}

it('keeps focus through a scrollbar jump and tabs to the logical neighbor', () => {
  const { container, rerender } = render(<List rows={files.slice(0, 80)} />);
  const viewport = container.firstElementChild as HTMLElement;
  Object.defineProperties(viewport, {
    clientHeight: { value: 400 },
    scrollHeight: { get: () => parseFloat((viewport.firstElementChild as HTMLElement).style.height) },
  });
  const scroll = (top: number) => act(() => {
    viewport.scrollTop = top;
    viewport.dispatchEvent(new Event('scroll'));
  });
  scroll(74 * 70);
  expect(container.querySelectorAll('button').length).toBeLessThan(15);
  const opener = container.querySelector<HTMLButtonElement>('[data-explorer-item="72"]')!;
  opener.focus();
  rerender(<List rows={files} />);
  expect(viewport.scrollTop).toBe(74 * 70);
  scroll(74 * 396);
  expect(container.querySelector('[data-explorer-item="400"]')).toBeTruthy();
  expect(document.activeElement).toBe(opener);
  act(() => { opener.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true })); });
  expect(document.activeElement?.textContent).toBe('73');
  expect(viewport.scrollTop).toBe(74 * 73);
  rerender(<List rows={files.slice(0, 1)} />);
  expect(container.querySelectorAll('button')).toHaveLength(1);
  expect((viewport.firstElementChild as HTMLElement).style.height).toBe('');
});
