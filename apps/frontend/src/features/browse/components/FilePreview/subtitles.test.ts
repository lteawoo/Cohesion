import { expect, it } from 'vitest';
import { parseSubtitles } from './subtitles';

function parse(source: string, path: string) {
  return parseSubtitles(new TextEncoder().encode(source).buffer, { path, label: path, language: '' });
}

it('ends SAMI cues independently for each class and preserves line breaks', () => {
  const tracks = parse('<style>.KR {lang: ko;} .EN {lang: en;}</style><sync start=100><p class=KR>첫 줄<br>둘째 줄<p class=EN>first<sync start=250><p class=EN>&nbsp;<sync start=400><p class=KR>&nbsp;', 'demo.SMI');
  expect(tracks.map(t => t.language)).toEqual(['ko', 'en']);
  expect(tracks[0].vtt).toContain('00:00:00.100 --> 00:00:00.400\n첫 줄\n둘째 줄');
  expect(tracks[1].vtt).toContain('00:00:00.100 --> 00:00:00.250\nfirst');
});

it('normalizes SRT timestamp separators without changing the dialogue', () => {
  expect(parse('1\r\n00:00:01,000 --> 00:00:02,500\r\n1,000', 'demo.srt')[0].vtt)
    .toContain('00:00:01.000 --> 00:00:02.500\n1,000');
  expect(parse('invalid', 'demo.srt')).toEqual([]);
});

it('accepts WebVTT cues with identifiers and skips files containing only comments', () => {
  const cue = '00:01.000 --> 00:00:02.000 align:start\nCaption';
  const source = `WEBVTT\n\nintro\n${cue}`;
  expect(parse(source, 'demo.vtt')[0].vtt).toBe(source);
  expect(parse(`WEBVTT\n\nNOTE\n${cue}`, 'demo.vtt')).toEqual([]);
});

it.each(['le', 'be'])('decodes UTF-16%s SAMI with a byte order mark', (order: string) => {
  const source = '\uFEFF<SYNC Start=125><P Class=KRCC>안녕<Sync Start=1100><P>&nbsp;';
  const bytes = new Uint8Array(source.length * 2);
  const view = new DataView(bytes.buffer);
  for (let i = 0; i < source.length; i++) view.setUint16(i * 2, source.charCodeAt(i), order === 'le');
  const [track] = parseSubtitles(bytes.buffer, { path: 'film.smi', label: 'film.smi', language: '' });
  expect(track.language).toBe('ko');
  expect(track.vtt).toContain('안녕');
});

it('decodes legacy Korean SAMI bytes', () => {
  const prefix = new TextEncoder().encode('<SYNC Start=0><P Class=KRCC>');
  const bytes = Uint8Array.from([...prefix, 0xbe, 0xc8, 0xb3, 0xe7]); // CP949 안녕
  const [track] = parseSubtitles(bytes.buffer, { path: 'film.smi', label: 'film.smi', language: '' });
  expect(track.vtt).toContain('안녕');
});
