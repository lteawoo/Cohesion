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
