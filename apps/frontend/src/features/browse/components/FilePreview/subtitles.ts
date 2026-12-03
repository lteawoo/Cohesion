import { apiFetch } from '@/api/client';
import type { FileNode } from '../../types';

export type SubtitleFile = { path: string; label: string; language: string };
export type SubtitleTrack = { label: string; language: string; vtt: string };
export type SubtitleChoice = { file: SubtitleFile; index: number };

export function isSamiSubtitle(file: SubtitleFile) {
  return /\.(sami|smi)$/i.test(file.path);
}

function parseLanguage(tag: string) {
  if (!tag) return undefined;
  try {
    return new Intl.Locale(tag.replaceAll('_', '-'));
  } catch {
    return undefined;
  }
}

export function orderSubtitleChoices(
  files: SubtitleFile[],
  sami: ReadonlyMap<string, SubtitleTrack[]> | undefined,
  preferredLanguages: readonly string[],
) {
  const preferences = preferredLanguages.map(parseLanguage).filter(language => language !== undefined);
  function rank(tag: string) {
    const candidate = parseLanguage(tag);
    if (!candidate) return preferences.length * 3 + 1;
    const preference = preferences.findIndex(language => language.language === candidate.language);
    if (preference === -1) return preferences.length * 3 + 1;
    const language = preferences[preference];
    const specificity = candidate.baseName === language.baseName ? 0 : candidate.baseName === language.language ? 1 : 2;
    return preference * 3 + specificity;
  }

  return files.flatMap(file => {
    const tracks = sami?.get(file.path) ?? [file];
    return tracks.map((track, index) => ({ file, index, rank: rank(track.language) }));
  }).sort((first, second) => first.rank - second.rank);
}

type SubtitleListing = { matching: SubtitleFile[]; others: SubtitleFile[] };

function subtitleLanguage(videoStem: string, subtitleStem: string): string | undefined {
  const base = subtitleStem.normalize('NFC').toLowerCase();
  if (base === videoStem) return '';
  if (!base.startsWith(videoStem)) return undefined;
  const suffix = base.slice(videoStem.length);
  const tag = /^\.([a-z]{2,3}(?:-[a-z0-9]{2,8})*)$/.exec(suffix)?.[1];
  if (tag) return tag === 'kor' ? 'ko' : tag;

  // Require a separator or a bracketed label so names like "Film2" never match "Film".
  const label = suffix.replace(/^[ ._-]+/, '');
  const enclosed = /^\((.+)\)$|^\[(.+)\]$/.exec(label);
  if (label === suffix && !enclosed) return undefined;
  const hint = (enclosed?.[1] ?? enclosed?.[2] ?? label).replace(/\s+/g, '');
  if (['한글', '한글자막', '한국어', '한국어자막', 'kor', 'ko'].includes(hint)) return 'ko';
  return hint === '자막' ? '' : undefined;
}

export async function listSubtitles(url: string, signal: AbortSignal): Promise<SubtitleListing> {
  const preview = new URL(url, window.location.origin);
  const path = preview.searchParams.get('path')!;
  const slash = path.lastIndexOf('/');
  const stem = path.slice(slash + 1).replace(/\.[^.]+$/, '').normalize('NFC').toLowerCase();
  const folder = slash < 0 ? '' : path.slice(0, slash);
  const browse = preview.pathname.replace(/\/preview$/, '/browse');
  const response = await apiFetch(browse + '?path=' + encodeURIComponent(folder), { signal });
  if (!response.ok) throw new Error('Subtitle listing failed');
  const files: FileNode[] | null = await response.json();
  const listing: SubtitleListing = { matching: [], others: [] };
  for (const { name, path, isDir } of files ?? []) {
    const match = /^(.*)\.(vtt|srt|smi|sami)$/i.exec(name);
    if (isDir || !match) continue;
    const language = subtitleLanguage(stem, match[1]);
    const file = { path, label: name, language: language ?? '' };
    if (language === undefined) listing.others.push(file);
    else listing.matching.push(file);
  }
  return listing;
}

function timestamp(ms: number) {
  const pad = (n: number) => String(n).padStart(2, '0');
  return pad(Math.floor(ms / 3600000)) + ':' + pad(Math.floor(ms / 60000) % 60) + ':' +
    pad(Math.floor(ms / 1000) % 60) + '.' + String(ms % 1000).padStart(3, '0');
}

// A SAMI sync can update just one language. Each class keeps its own end time.
function samiTracks(source: string, file: SubtitleFile): SubtitleTrack[] {
  const tracks = new Map<string, { cues: string[]; start: number; text: string }>();
  const template = document.createElement('template');
  const syncs = Array.from(source.matchAll(/<sync\b[^<>]*?\sstart\s*=\s*["']?(\d+)["']?[^>]*>/gi));
  function finish(track: { cues: string[]; start: number; text: string }, end: number) {
    if (track.text && end > track.start) {
      track.cues.push(timestamp(track.start) + ' --> ' + timestamp(end) + '\n' + track.text);
    }
  }
  for (const [index, sync] of syncs.entries()) {
    const start = Number(sync[1]);
    if (!Number.isSafeInteger(start)) continue;
    template.innerHTML = source.slice(sync.index! + sync[0].length, syncs[index + 1]?.index);
    template.content.querySelectorAll('script, style').forEach(node => node.remove());
    template.content.querySelectorAll('br').forEach(node => node.replaceWith('\n'));
    const paragraphs = Array.from(template.content.querySelectorAll('p'));
    for (const node of paragraphs.length ? paragraphs : [template.content]) {
      const id = node instanceof Element ? node.className.toLowerCase().trim() : '';
      const track = tracks.get(id) ?? { cues: [], start, text: '' };
      finish(track, start);
      track.start = start;
      track.text = (node.textContent ?? '').split('\n').map(line => line.trim()).filter(Boolean).join('\n')
        .replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
      tracks.set(id, track);
    }
  }
  const languages = new Map<string, string>();
  for (const rule of source.matchAll(/\.([\w-]+)\s*\{[^}]*?\blang\s*:\s*([\w-]+)/gi)) {
    languages.set(rule[1].toLowerCase(), rule[2]);
  }
  return Array.from(tracks).flatMap(([id, track]) => {
    finish(track, track.start + 5000);
    if (!track.cues.length) return [];
    const language = languages.get(id) || ({ krcc: 'ko', encc: 'en' } as Record<string, string>)[id] || file.language;
    return [{ label: languages.get(id) || id || file.label, language, vtt: 'WEBVTT\n\n' + track.cues.join('\n\n') + '\n' }];
  });
}

function hasWebVttCue(source: string) {
  const timing = /^[ \t]*(?:\d{2,}:)?[0-5]\d:[0-5]\d\.\d{3}[ \t]+-->[ \t]+(?:\d{2,}:)?[0-5]\d:[0-5]\d\.\d{3}(?:[ \t]|$)/m;
  return source.split(/\n[ \t]*\n+/).some(block => !/^NOTE(?:[ \t\n]|$)/.test(block) && timing.test(block));
}

function decodeSubtitle(bytes: ArrayBuffer) {
  const [first, second] = new Uint8Array(bytes, 0, Math.min(2, bytes.byteLength));
  if (first === 0xff && second === 0xfe) return new TextDecoder('utf-16le', { fatal: true }).decode(bytes);
  if (first === 0xfe && second === 0xff) return new TextDecoder('utf-16be', { fatal: true }).decode(bytes);
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder('euc-kr', { fatal: true }).decode(bytes);
  }
}

export function parseSubtitles(bytes: ArrayBuffer, file: SubtitleFile): SubtitleTrack[] {
  const source = decodeSubtitle(bytes).replace(/\r\n?/g, '\n').trim();
  if (isSamiSubtitle(file)) return samiTracks(source, file);
  let vtt = source;
  if (/\.srt$/i.test(file.path)) {
    const cues = source.split(/\n[ \t]*\n/).flatMap(block => {
      const match = /^(?:\d+\n)?(\d{1,}:\d{2}:\d{2})[,.](\d{3})\s*-->\s*(\d{1,}:\d{2}:\d{2})[,.](\d{3})[^\n]*\n([\s\S]+)$/.exec(block.trim());
      return match ? [match[1].padStart(8, '0') + '.' + match[2] + ' --> ' + match[3].padStart(8, '0') + '.' + match[4] + '\n' + match[5]] : [];
    });
    if (!cues.length) return [];
    vtt = 'WEBVTT\n\n' + cues.join('\n\n') + '\n';
  } else if (!/^WEBVTT(?:[ \t\n]|$)/.test(vtt) || !hasWebVttCue(vtt)) return [];
  return [{ label: file.label, language: file.language, vtt }];
}

export async function readSubtitles(url: string, file: SubtitleFile, signal: AbortSignal) {
  const preview = new URL(url, window.location.origin);
  preview.search = new URLSearchParams({ path: file.path, format: 'subtitle' }).toString();
  const response = await apiFetch(preview.pathname + preview.search, { signal, cache: 'no-store', redirect: 'error' });
  if (!response.ok) throw new Error('Subtitle unavailable');
  const tracks = parseSubtitles(await response.arrayBuffer(), file);
  if (!tracks.length) throw new Error('No subtitle cues');
  return tracks;
}
