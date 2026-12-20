import { useCallback, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type RefObject } from 'react';
import type { FileNode, ViewMode } from '../types';
import { ExplorerRows } from './explorerRows';

export interface WindowPosition {
  start: number;
  total: number;
  pinned?: number;
}

interface Layout {
  rows: ExplorerRows;
  width: number;
  files: FileNode[];
  scope: string | null;
  mode: ViewMode;
}

type Anchor = { path: string; offset: number };

export function useExplorerWindow(
  files: FileNode[],
  mode: ViewMode,
  scope: string | null,
  viewportRef: RefObject<HTMLDivElement | null>,
  elements: RefObject<Map<string, HTMLElement>>,
  searchAnchorRef?: RefObject<Anchor | undefined>,
) {
  // Window the first full search page too, so appending page two never
  // replaces a full-height list with an unmeasured slice.
  const active = files.length >= 80;
  const body = useRef<HTMLDivElement>(null);
  const layout = useRef<Layout | null>(null);
  const dragging = useRef<string | null>(null);
  const pendingFocus = useRef<{ path: string; action?: boolean } | null>(null);
  const [range, setRange] = useState({ start: 0, end: 30, pinned: -1 });
  const start = active && range.start < files.length ? range.start : 0;
  const end = active ? (start === range.start ? range.end : 30) : files.length;
  const pinned = active && files[range.pinned] && (range.pinned < start || range.pinned >= end) ? range.pinned : -1;
  const visible = useMemo(() => {
    if (!active) return files;
    const slice = files.slice(start, end);
    if (pinned >= 0) slice.push(files[pinned]);
    return slice;
  }, [active, files, start, end, pinned]);

  const update = useCallback((restore?: Anchor) => {
    const root = viewportRef.current;
    const host = body.current;
    if (!root || !host || root.hidden || !active || !root.clientHeight) return;
    const grid = host.querySelector('.explorer-album-grid');
    const css = grid && getComputedStyle(grid);
    const columns = css ? css.gridTemplateColumns.split(' ').length : 1;
    const gap = css ? parseFloat(css.rowGap) || 0 : 0;
    const width = host.clientWidth;
    const prev = layout.current;
    const origin = host.offsetTop;
    const y = root.scrollTop - origin;
    const atBottom = root.scrollTop > 0 && root.scrollHeight - root.scrollTop - root.clientHeight <= 1;
    const changed = !prev || prev.width !== width || prev.files !== files || prev.mode !== mode ||
      prev.rows.columns !== columns || prev.scope !== scope;
    const rows = changed ? new ExplorerRows(files.length, columns, grid ? 202 + gap : 74, gap) : prev.rows;
    if (changed) {
      layout.current = { rows, files, width, scope, mode };
      if (!restore && prev && prev.scope === scope && y > 0) {
        const row = prev.rows.rowAt(y);
        restore = { path: prev.files[row * prev.rows.columns].path, offset: prev.rows.top(row) - y };
      }
    }
    let target = y;
    if (restore) {
      const index = files.findIndex(item => item.path === restore.path);
      if (index >= 0) target = rows.top(Math.floor(index / columns)) - restore.offset;
    }
    const anchor = rows.rowAt(target);
    const before = rows.top(anchor);
    // Grid cells stretch to the tallest card. Only measure complete, aligned rows.
    if (start % columns === 0) {
      for (let i = start; i < Math.min(files.length, end); i += columns) {
        const height = elements.current.get(files[i].path)?.getBoundingClientRect().height;
        if (height) rows.measure(i / columns, height / (host.currentCSSZoom || 1));
      }
    }
    target += rows.top(anchor) - before;
    const next = rows.range(target, root.clientHeight);
    // The previous slice can still be mounted during a jump. Its height must
    // never constrain scrollTop while React is replacing the rows.
    host.style.paddingTop = next.paddingTop + 'px';
    host.style.height = rows.top(rows.count) - gap + 'px';
    if (atBottom && !changed && !restore) root.scrollTop = root.scrollHeight;
    else if (target !== y) root.scrollTop = origin + target;

    const focus = document.activeElement?.closest<HTMLElement>('[data-explorer-item]');
    const keep = dragging.current ?? (focus && host.contains(focus) ? focus.dataset.explorerItem : null);
    const local = keep ? visible.findIndex(item => item.path === keep) : -1;
    const index = local < 0 ? -1 : local + start === end ? pinned : local + start;
    const pin = index < next.start || index >= next.end ? index : -1;
    setRange(old => old.start === next.start && old.end === next.end && old.pinned === pin
      ? old : { start: next.start, end: next.end, pinned: pin });
  }, [active, elements, files, mode, scope, viewportRef, visible, start, end, pinned]);

  useLayoutEffect(() => {
    const root = viewportRef.current;
    const host = body.current;
    if (!active || !root || !host) {
      layout.current = null;
      if (host) {
        host.style.paddingTop = '';
        host.style.height = '';
      }
      return;
    }
    const sync = () => update();
    update(searchAnchorRef?.current);
    if (searchAnchorRef) searchAnchorRef.current = undefined;
    const table = host.querySelector('table');
    table?.setAttribute('aria-rowcount', String(files.length));
    const pending = pendingFocus.current;
    const row = pending && elements.current.get(pending.path);
    if (row) {
      pendingFocus.current = null;
      const action = pending.action && row.querySelector<HTMLElement>('[data-item-action]');
      (action || row).focus({ preventScroll: true });
    }
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(sync);
    observer?.observe(root);
    for (const el of elements.current.values()) observer?.observe(el);
    root.addEventListener('scroll', sync);
    return () => {
      root.removeEventListener('scroll', sync);
      observer?.disconnect();
      table?.removeAttribute('aria-rowcount');
    };
  }, [active, update, elements, files, viewportRef, searchAnchorRef]);

  const reveal = useCallback((path: string, action = false) => {
    if (!active || !files.some(item => item.path === path)) return;
    pendingFocus.current = { path, action };
    update({ path, offset: 0 });
    const row = elements.current.get(path);
    if (row) {
      pendingFocus.current = null;
      const button = action && row.querySelector<HTMLElement>('[data-item-action]');
      (button || row).focus({ preventScroll: true });
    }
  }, [active, files, elements, update]);

  const onKeyDownCapture = (event: KeyboardEvent<HTMLDivElement>) => {
    if (!active || event.key !== 'Tab' || !(event.target instanceof HTMLElement)) return;
    const row = event.target.closest<HTMLElement>('[data-explorer-item]');
    if (!row || (event.shiftKey ? event.target !== row : event.target === row && row.querySelector('[data-item-action]'))) return;
    const local = visible.findIndex(item => item.path === row.dataset.explorerItem);
    if (local < 0) return;
    const index = start + local === end ? pinned : start + local;
    const next = index + (event.shiftKey ? -1 : 1);
    if (files[next] && (next < start || next >= end || index === pinned)) {
      event.preventDefault();
      reveal(files[next].path, event.shiftKey);
    }
  };

  const intersect = useCallback((rect: Parameters<ExplorerRows['intersect']>[0]) => {
    const current = layout.current;
    const host = body.current;
    if (!current || !host) return undefined;
    const { rows, width, files } = current;
    return rows.intersect({ ...rect, top: rect.top - host.offsetTop, bottom: rect.bottom - host.offsetTop }, width)
      .map(index => files[index].path);
  }, []);

  return {
    visible, reveal, intersect,
    position: active ? { start, total: files.length, pinned: pinned >= 0 ? pinned : undefined } : undefined,
    container: {
      style: active ? { boxSizing: 'border-box' as const, overflow: 'clip' } : undefined,
      ref: body, onKeyDownCapture,
      onBlurCapture: () => { if (pinned >= 0) update(); },
      onDragStartCapture: (event: React.DragEvent) => {
        dragging.current = (event.target as HTMLElement).closest<HTMLElement>('[data-explorer-item]')?.dataset.explorerItem ?? null;
      },
      onDragEndCapture: () => { dragging.current = null; update(); },
    },
  };
}
