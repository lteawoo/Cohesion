import { folders, kind, type Entry, type Report, type Tile } from './model';

export type IndexedEntry = Entry & { i: number };
const kinds = ['video', 'photos', 'audio', 'docs', 'other'] as const;

// Keep report indexes stable across sorting, filtering and cross-space comparisons.
export function analyze(report: Report, id: number) {
  const spaces = report.spaces.filter((space) => !id || space.id === id);
  const files: IndexedEntry[] = [];
  const categories: Record<string, IndexedEntry[]> = { large: [], old: [], duplicate: [] };
  const keepers = new Map<number, number>();
  const bytes = { video: 0, photos: 0, audio: 0, docs: 0, other: 0 };
  for (const name of kinds) categories[name] = [];

  const groups = new Set<number>();
  if (id) {
    for (const f of report.files) {
      if (f.spaceId === id && f.group) groups.add(f.group);
    }
  }
  const cutoff = new Date(report.at);
  const yearAgo = cutoff.setFullYear(cutoff.getFullYear() - 1);
  for (let i = 0; i < report.files.length; i++) {
    const source = report.files[i];
    if (source.group && source.keep) keepers.set(source.group, i);
    const inScope = !id || source.spaceId === id;
    if (!inScope && !(source.group && groups.has(source.group))) continue;
    const file = { ...source, i };
    if (file.group) categories.duplicate.push(file);
    if (!inScope) continue;

    files.push(file);
    const type = kind(file);
    categories[type].push(file);
    bytes[type] += file.size;
    if (file.size >= 2 ** 30) categories.large.push(file);
    if (Date.parse(file.modified) <= yearAgo) categories.old.push(file);
  }
  categories.duplicate.sort((a, b) => a.group! - b.group!);
  return {
    files,
    categories,
    keepers,
    spaces,
    types: kinds.map((name) => ({ name, count: categories[name].length, bytes: bytes[name] })),
    used: spaces.reduce((sum, s) => sum + s.usage.usedBytes, 0),
    trash: spaces.reduce((sum, s) => sum + s.usage.trashBytes, 0),
    quota: id ? spaces[0]?.usage.quotaBytes : undefined,
  };
}

// Navigating folders does not need to regroup duplicates or recalculate file types.
export function folderView(files: IndexedEntry[], id: number, prefix: string, spaces: Report['spaces']) {
  const show = prefix ? files.filter((f) => f.path.startsWith(prefix)) : files;
  const direct = show.filter((f) => f.path.lastIndexOf('/') + 1 === prefix.length);
  if (id) return { tiles: folders(show, prefix), show, direct };

  const totals = new Map<number, Tile>();
  for (const { id } of spaces) totals.set(id, { name: String(id), bytes: 0, count: 0 });
  for (const file of files) {
    const tile = totals.get(file.spaceId);
    if (!tile) continue;
    tile.bytes += file.size;
    tile.count++;
  }
  return { tiles: [...totals.values()].sort((a, b) => b.bytes - a.bytes), show, direct };
}
