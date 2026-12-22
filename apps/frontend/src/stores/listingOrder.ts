import type { FileNode, SortConfig } from '../features/browse/types';

interface Order extends SortConfig {
  sorted: FileNode[];
}

// A snapshot belongs to one immutable source array. No chain of past listings.
const orders = new WeakMap<FileNode[], Order>();
const invalidDates = new WeakSet<FileNode[]>();

export function markInvalidDates(sorted: FileNode[]) {
  invalidDates.add(sorted);
}

export function rememberOrder(rows: FileNode[], order: Order) {
  orders.set(rows, order);
}

export function existingOrder<T extends FileNode>(rows: T[], sortBy: SortConfig['sortBy'], sortOrder: SortConfig['sortOrder']) {
  const order = orders.get(rows);
  if (order?.sortBy === sortBy && order.sortOrder === sortOrder) return order.sorted as T[];
}

export function updateOrder(rows: FileNode[], next: FileNode[], remove: number[], put: { index: number; file: FileNode }[]) {
  const order = orders.get(rows);
  if (!order || next.length < 256) return;
  const { sortBy, sortOrder, sorted } = order;
  if (sortBy === 'modTime' && (invalidDates.has(sorted)
    || put.some(({ file }) => !Number.isFinite(Date.parse(file.modTime))))) return;
  const removed = new Set(remove.map(index => rows[index]));
  const kept = sorted.filter(file => !removed.has(file));
  if (kept.length + put.length !== next.length) return;
  const direction = sortOrder === 'ascend' ? 1 : -1;
  let positions: Map<FileNode, number> | undefined;
  const compare = (a: FileNode, b: FileNode) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    const value = sortBy === 'name' ? a.name.localeCompare(b.name)
      : sortBy === 'size' ? a.size - b.size : Date.parse(a.modTime) - Date.parse(b.modTime);
    if (value !== 0) return direction * value;
    // Match stable full sorting, even for equal sizes and timestamps.
    if (!positions) {
      positions = new Map();
      next.forEach((file, index) => positions!.set(file, index));
    }
    return positions.get(a)! - positions.get(b)!;
  };

  const changed = put.map(item => item.file).sort(compare);
  const result: FileNode[] = [];
  let cursor = 0;
  for (const file of changed) {
    let low = cursor;
    let high = kept.length;
    while (low < high) {
      const mid = (low + high) >>> 1;
      const cmp = compare(kept[mid], file);
      if (!Number.isFinite(cmp)) return;
      if (cmp < 0) low = mid + 1;
      else high = mid;
    }
    while (cursor < low) result.push(kept[cursor++]);
    result.push(file);
  }
  while (cursor < kept.length) result.push(kept[cursor++]);
  rememberOrder(next, { sortBy, sortOrder, sorted: result });
}
