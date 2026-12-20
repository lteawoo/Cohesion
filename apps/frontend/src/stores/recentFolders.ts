import type { FileNode } from '@/features/browse/types';
import type { Space } from '@/features/space/types';

const MAX_FOLDERS = 8;
const MAX_ITEMS = 120_000;
const LIFETIME_MS = 30_000;

interface Listing {
  space: Space;
  rows: FileNode[];
  expires: number;
}

// Only hold references to the last successful listings of this browser session.
export class RecentFolders {
  private readonly listings = new Map<string, Listing>();

  clear() {
    this.listings.clear();
  }

  reconcile(spaces: Space[]) {
    for (const [key, entry] of this.listings) {
      if (!spaces.includes(entry.space)) this.listings.delete(key);
    }
  }

  get(space: Space, path: string) {
    const key = space.id + ':' + path;
    const entry = this.listings.get(key);
    if (!entry) return;
    this.listings.delete(key);
    if (entry.space !== space || entry.expires <= Date.now()) return;
    this.listings.set(key, entry);
    return entry.rows;
  }

  put(space: Space, path: string, rows: FileNode[]) {
    const key = space.id + ':' + path;
    this.listings.delete(key);
    if (space.source_kind || rows.length > MAX_ITEMS) return;
    const now = Date.now();
    let count = rows.length;
    for (const [id, entry] of this.listings) {
      if (entry.expires <= now) this.listings.delete(id);
      else count += entry.rows.length;
    }
    for (const [id, entry] of this.listings) {
      if (this.listings.size < MAX_FOLDERS && count <= MAX_ITEMS) break;
      this.listings.delete(id);
      count -= entry.rows.length;
    }
    this.listings.set(key, { space, rows, expires: now + LIFETIME_MS });
  }
}
