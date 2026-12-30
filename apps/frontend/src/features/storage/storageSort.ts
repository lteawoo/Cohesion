import type { SortConfig } from '@/features/browse/types';
import type { Entry } from './model';

export interface SortRequest extends SortConfig {
  language: string;
  keys: string[] | number[];
}

// Only clone one primitive per row across the worker boundary.
export function sortRequest(rows: Entry[], order: SortConfig, language: string): SortRequest {
  const keys =
    order.sortBy === 'size'
      ? rows.map((f) => f.size)
      : order.sortBy === 'name'
        ? rows.map((f) => f.path)
        : rows.map((f) => f.modified);
  return { ...order, language, keys };
}

export function sortedIndexes({ sortBy, sortOrder, keys, language }: SortRequest): Uint32Array {
  const direction = sortOrder === 'ascend' ? 1 : -1;
  const indexes = new Uint32Array(keys.length);
  for (let i = 0; i < indexes.length; i++) indexes[i] = i;
  if (sortBy === 'name') {
    const names = (keys as string[]).map((path) => path.slice(path.lastIndexOf('/') + 1));
    const compare = new Intl.Collator(language, { numeric: true }).compare;
    return indexes.sort((a, b) => direction * compare(names[a], names[b]));
  }
  const values =
    sortBy === 'modTime' ? (keys as string[]).map((value) => Date.parse(value)) : (keys as number[]);
  return indexes.sort((a, b) => direction * (values[a] - values[b]));
}
