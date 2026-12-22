import { useEffect, useMemo } from 'react';
import { existingOrder, markInvalidDates, rememberOrder } from '../../../stores/listingOrder';
import type { FileNode, SortConfig } from '../types';

/**
 * 파일/폴더 목록을 정렬하는 훅
 * - 폴더 우선 정렬
 * - sortConfig에 따른 2차 정렬 (이름/수정일/크기)
 * - 오름차순/내림차순 지원
 */
export function useSortedContent<T extends FileNode>(
  content: T[] | null,
  sortConfig: SortConfig | null
): T[] {
  const sortBy = sortConfig?.sortBy;
  const sortOrder = sortConfig?.sortOrder;
  const sorted = useMemo(() => {
    if (!Array.isArray(content)) return [];
    if (!sortBy || !sortOrder) return content;
    return existingOrder(content, sortBy, sortOrder) ?? sortFiles(content, { sortBy, sortOrder });
  }, [content, sortBy, sortOrder]);
  useEffect(() => {
    if (content && sortBy && sortOrder) rememberOrder(content, { sorted, sortBy, sortOrder });
  }, [content, sorted, sortBy, sortOrder]);
  return sorted;
}

export function sortFiles<T extends FileNode>(content: T[], { sortBy, sortOrder }: SortConfig): T[] {
  const direction = sortOrder === 'ascend' ? 1 : -1;
  if (sortBy === 'modTime') {
    const timed = content.map(file => ({ file, time: Date.parse(file.modTime) }));
    const sorted = timed.sort((a, b) => a.file.isDir !== b.file.isDir
        ? (a.file.isDir ? -1 : 1)
        : direction * (a.time - b.time))
      .map(entry => entry.file);
    if (timed.some(entry => !Number.isFinite(entry.time))) markInvalidDates(sorted);
    return sorted;
  }

  if (sortBy === 'size') {
    return [...content].sort((a, b) => a.isDir !== b.isDir
      ? (a.isDir ? -1 : 1)
      : direction * (a.size - b.size));
  }
  return [...content].sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    return direction * a.name.localeCompare(b.name);
  });
}
