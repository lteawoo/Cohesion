import { useEffect, useMemo, useState, type RefObject } from 'react';
import type { FileNode, ViewMode } from '../types';
import { useFileProgress, type ProgressFile } from './useFileProgress';

type Source = { spaceId: number; path: string };

export function useExplorerProgress(
  rows: FileNode[],
  sourceFor: (rowPath: string) => Source | null,
  elements: RefObject<Map<string, HTMLElement>>,
  viewMode: ViewMode,
) {
  const targets = useMemo(() => {
    const byRow = new Map<string, ProgressFile>();
    for (const row of rows) {
      // The viewer can recognize media by content even when a file has no extension.
      if (row.isDir) continue;
      const source = sourceFor(row.path);
      if (source) byRow.set(row.path, { spaceId: source.spaceId, path: source.path, size: row.size, modTime: row.modTime });
    }
    return byRow;
  }, [rows, sourceFor]);

  const [visible, setVisible] = useState<string[]>([]);
  useEffect(() => {
    if (!targets.size) return;
    if (typeof IntersectionObserver === 'undefined') return;
    const byElement = new Map<Element, string>();
    const inView = new Set<string>();
    const observer = new IntersectionObserver(entries => {
      // The shelf stays mounted behind its viewer. Keep those records subscribed until it returns.
      if (entries[0]?.target.closest('[hidden]')) return;
      for (const entry of entries) {
        const path = byElement.get(entry.target);
        if (path === undefined) continue;
        if (entry.isIntersecting) inView.add(path);
        else inView.delete(path);
      }
      setVisible([...inView]);
    }, { rootMargin: '160px' });
    for (const rowPath of targets.keys()) {
      const element = elements.current.get(rowPath);
      if (!element) continue;
      byElement.set(element, rowPath);
      observer.observe(element);
    }
    return () => observer.disconnect();
  }, [targets, elements, viewMode]);

  const requested = useMemo(() => {
    if (typeof IntersectionObserver === 'undefined') return [...targets.values()];
    return visible.flatMap(path => {
      const target = targets.get(path);
      return target ? [target] : [];
    });
  }, [targets, visible]);
  const lookup = useFileProgress(requested);
  return (row: FileNode) => {
    const target = targets.get(row.path);
    return target && lookup(target.spaceId, target.path);
  };
}
