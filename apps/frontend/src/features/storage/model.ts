export interface Entry {
  spaceId: number;
  path: string;
  size: number;
  modified: string;
  group?: number;
  keep?: boolean;
  protected?: boolean;
}
export interface Report {
  at: string;
  skipped: number;
  unavailable?: number[];
  files: Entry[];
  spaces: {
    id: number;
    usage: { spaceName: string; usedBytes: number; trashBytes: number; quotaBytes?: number };
    history: { day: string; bytes: number }[];
  }[];
}
export interface Job {
  id: string;
  state: 'idle' | 'running' | 'ready' | 'failed' | 'cancelled';
  done: number;
  total: number;
  report?: Report;
}
export const sizeOf = (files: Entry[]) => files.reduce((n, f) => n + f.size, 0);
export function kind(file: Entry) {
  const ext = file.path.split('.').pop()?.toLowerCase() || '';
  if (/^(mov|mp4|avi|webm|mkv|m4v|wmv)$/.test(ext)) return 'video';
  if (/^(png|webp|gif|heic|jpe?g|avif|bmp|tiff?)$/.test(ext)) return 'photos';
  if (/^(mp3|aac|flac|ogg|m4a|wav)$/.test(ext)) return 'audio';
  if (/^(docx?|xlsx?|pdf|txt|md|csv|pptx?)$/.test(ext)) return 'docs';
  return 'other';
}
export type Tile = { name: string; bytes: number; count: number };
export function folders(files: Entry[], prefix: string) {
  const groups = new Map<string, Tile>();
  for (const f of files) {
    const rest = f.path.slice(prefix.length);
    const name = rest.slice(0, rest.indexOf('/') + 1);
    const tile = groups.get(name) ?? { name, bytes: 0, count: 0 };
    tile.bytes += f.size;
    tile.count++;
    groups.set(name, tile);
  }
  return [...groups.values()].sort((a, b) => b.bytes - a.bytes);
}

// Split at the nearest half of the total weight, along the longer axis.
export function layout(
  tiles: Tile[],
  x = 0,
  y = 0,
  w = 100,
  h = 100,
): (Tile & { x: number; y: number; w: number; h: number })[] {
  if (!tiles.length) return [];
  if (tiles.length === 1) return [{ ...tiles[0], x, y, w, h }];
  const sum = tiles.reduce((s, t) => s + t.bytes, 0);
  let cut = 1,
    left = tiles[0].bytes;
  while (cut < tiles.length - 1 && left + tiles[cut].bytes / 2 < sum / 2) left += tiles[cut++].bytes;
  const part = sum ? left / sum : cut / tiles.length;
  const dw = w * part,
    dh = h * part;
  return w * 2 >= h
    ? [...layout(tiles.slice(0, cut), x, y, dw, h), ...layout(tiles.slice(cut), x + dw, y, w - dw, h)]
    : [...layout(tiles.slice(0, cut), x, y, w, dh), ...layout(tiles.slice(cut), x, y + dh, w, h - dh)];
}
