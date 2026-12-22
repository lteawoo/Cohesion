import { useMemo } from 'react';
import type { FileNode } from '../types';

export function useSelectedContent(paths: Set<string>, index: Map<string, FileNode>) {
  return useMemo(() => {
    const items: FileNode[] = [];
    let filesOnly = paths.size > 0;
    for (const path of paths) {
      const item = index.get(path);
      if (!item || item.isDir) filesOnly = false;
      if (item) items.push(item);
    }
    return { items, filesOnly };
  }, [paths, index]);
}
