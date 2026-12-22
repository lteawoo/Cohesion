import type { FileNode } from '@/features/browse/types';
import { updateOrder } from './listingOrder';

export const listingHeader = 'X-Cohesion-Listing';
export const listingVersions = new WeakMap<FileNode[], string>();

interface ListingDelta {
  base: string;
  remove: number[];
  put: { index: number; file: FileNode }[];
}

export function applyListing(rows: FileNode[], base: string | undefined, response: FileNode[] | ListingDelta) {
  if (Array.isArray(response)) return response;
  if (!base || response.base !== base) throw new Error('Listing version mismatch');
  const { remove, put } = response;
  if (!remove.length && !put.length) return rows;

  const next: FileNode[] = [];
  let removed = 0;
  let added = 0;
  for (let i = 0; i <= rows.length; i++) {
    while (put[added]?.index === next.length) next.push(put[added++].file);
    if (i === rows.length) break;
    if (remove[removed] === i) removed++;
    else next.push(rows[i]);
  }
  if (removed !== remove.length || added !== put.length) throw new Error('Invalid listing positions');
  updateOrder(rows, next, remove, put);
  return next;
}
