import { act, render } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { useVideoSubtitles } from './useVideoSubtitles';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

const fetchPreview = vi.mocked(apiFetch);
const videoUrl = (name: string) => `/api/spaces/1/preview?path=${encodeURIComponent(`/movies/${name}.mp4`)}`;
const listing = (...names: string[]) => Response.json(names.map(name => ({ name, path: `/movies/${name}`, isDir: false })));
const srt = () => new Response('1\n00:00:00,000 --> 00:00:02,000\nCaption');

function Player({ name, quality = 'original' }: { name: string; quality?: string }) {
  const { controls, track } = useVideoSubtitles(videoUrl(name));
  return <><video key={quality}>{track}</video>{controls}</>;
}

beforeEach(() => {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['en-GB', 'ko-KR']);
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = vi.fn(() => 'blob:subtitle');
    static revokeObjectURL = vi.fn();
  });
});

afterEach(() => {
  fetchPreview.mockReset();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('chooses a matching regional language without loading unrelated or lower priority files', async () => {
  fetchPreview.mockResolvedValueOnce(listing('other.en-gb.srt', 'movie.en.srt', 'movie.ko.srt', 'movie.en-gb.srt'))
    .mockResolvedValueOnce(srt());
  const view = render(<Player name="movie" />);

  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('en-gb'));
  expect((view.getByRole('combobox') as HTMLSelectElement).value).toBe('["/movies/movie.en-gb.srt",0]');
  expect(fetchPreview.mock.calls.map(([url]: Parameters<typeof apiFetch>) => url)).toEqual([
    '/api/spaces/1/browse?path=%2Fmovies',
    '/api/spaces/1/preview?path=%2Fmovies%2Fmovie.en-gb.srt&format=subtitle',
  ]);
});

it('enables an exact language match without waiting for sequential SAMI inspection', async () => {
  let finish!: (response: Response) => void;
  fetchPreview.mockResolvedValueOnce(listing('movie.smi', 'movie.en-gb.srt', 'movie.sami'))
    .mockReturnValueOnce(new Promise(resolve => { finish = resolve; }))
    .mockResolvedValueOnce(srt())
    .mockResolvedValueOnce(new Response('invalid'));
  const view = render(<Player name="movie" />);

  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('en-gb'));
  expect(fetchPreview).toHaveBeenCalledTimes(3);

  await act(async () => { finish(new Response('invalid')); });
  expect(fetchPreview).toHaveBeenCalledTimes(4);
  expect(URL.createObjectURL).toHaveBeenCalledTimes(1);
});

it('finds the preferred language inside SAMI without fetching the file twice', async () => {
  fetchPreview.mockResolvedValueOnce(listing('movie.ko.srt', 'movie.smi')).mockResolvedValueOnce(new Response(
    '<style>.KR {lang: ko;} .EN {lang: en;}</style><sync start=0><p class=KR>자막<p class=EN>Caption',
  ));
  const view = render(<Player name="movie" />);

  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('en'));
  expect((view.getByRole('combobox') as HTMLSelectElement).value).toBe('["/movies/movie.smi",1]');
  expect(fetchPreview).toHaveBeenCalledTimes(2);
});

it('falls back to an available subtitle when the preferred file is invalid or unavailable', async () => {
  fetchPreview.mockResolvedValueOnce(listing('movie.srt', 'movie.en-gb.vtt', 'movie.ko.srt'))
    .mockResolvedValueOnce(new Response('WEBVTT\n\nNOTE No cues'))
    .mockRejectedValueOnce(new Error('Network request failed'))
    .mockResolvedValueOnce(srt());
  const view = render(<Player name="movie" />);

  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('und'));
  expect((view.getByRole('combobox') as HTMLSelectElement).value).toBe('["/movies/movie.srt",0]');
  expect(view.queryByRole('status')).toBeNull();
});

it('honors turning subtitles off while loading and through quality changes, then resets for a new video', async () => {
  let finish!: (response: Response) => void;
  fetchPreview.mockResolvedValueOnce(listing('movie.en.srt'))
    .mockReturnValueOnce(new Promise(resolve => { finish = resolve; }))
    .mockResolvedValueOnce(listing('next.ko.srt'))
    .mockResolvedValueOnce(srt());
  const view = render(<Player name="movie" />);
  const select = await view.findByRole('combobox') as HTMLSelectElement;
  expect(select.value).toBe('loading');
  // The selector can render before the effect starts the first subtitle request.
  await vi.waitFor(() => expect(fetchPreview).toHaveBeenCalledTimes(2));

  await act(async () => {
    select.value = '';
    select.dispatchEvent(new Event('change', { bubbles: true }));
    finish(srt());
  });
  view.rerender(<Player name="movie" quality="720p" />);
  expect(select.value).toBe('');
  expect(view.container.querySelector('track')).toBeNull();

  view.rerender(<Player name="next" />);
  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('ko'));
});

it('aborts subtitle reads on video change and ignores late results from the previous video', async () => {
  let finish!: (response: Response) => void;
  fetchPreview.mockResolvedValueOnce(listing('movie.en.srt'))
    .mockReturnValueOnce(new Promise(resolve => { finish = resolve; }))
    .mockResolvedValueOnce(listing('next.ko.srt'))
    .mockResolvedValueOnce(srt());
  const view = render(<Player name="movie" />);
  await vi.waitFor(() => expect(fetchPreview).toHaveBeenCalledTimes(2));
  view.rerender(<Player name="next" />);
  expect(fetchPreview.mock.calls[1][1]?.signal?.aborted).toBe(true);

  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('ko'));
  await act(async () => { finish(srt()); });
  expect(view.container.querySelector('track')?.srclang).toBe('ko');
});

it.each([' (한글)', '_자막', '[한국어 자막]'])('matches a Korean sidecar suffix %s, including Unicode-equivalent titles', async (suffix: string) => {
  const title = '영화';
  const matching = title.normalize('NFD') + suffix + '.SMI';
  fetchPreview.mockResolvedValueOnce(listing('영화2.smi', matching)).mockResolvedValueOnce(
    new Response('<sync start=0><p class=KRCC>한국어'),
  );
  const view = render(<Player name={title} />);
  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('ko'));
  const select = view.getByRole('combobox') as HTMLSelectElement;
  expect(select.value).toBe(JSON.stringify(['/movies/' + matching, 0]));
  expect(fetchPreview.mock.calls.map(([url]: Parameters<typeof apiFetch>) => url)).toEqual([
    '/api/spaces/1/browse?path=%2Fmovies',
    '/api/spaces/1/preview?' + new URLSearchParams({ path: '/movies/' + matching, format: 'subtitle' }),
  ]);
});

it('offers other subtitles without reading them until selected, reveals SAMI languages, and turns them off', async () => {
  const filename = '다른 이름.smi';
  fetchPreview.mockResolvedValueOnce(listing(filename)).mockResolvedValueOnce(new Response(
    '<sync start=0><p class=KRCC>안녕<p class=ENCC>Hello',
  ));
  const view = render(<Player name="movie" />);
  const select = await view.findByRole('combobox') as HTMLSelectElement;
  expect(select.value).toBe('');
  expect(view.getByRole('group', { name: 'filePreview.otherFolderSubtitles' }).textContent).toContain(filename);
  expect(fetchPreview).toHaveBeenCalledTimes(1);
  expect(view.queryByRole('status')).toBeNull();
  const choose = async (value: string) => {
    await act(async () => {
      select.value = value;
      select.dispatchEvent(new Event('change', { bubbles: true }));
    });
  };
  await choose(JSON.stringify(['/movies/' + filename, 0]));
  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('ko'));
  await choose(JSON.stringify(['/movies/' + filename, 1]));
  await vi.waitFor(() => expect(view.container.querySelector('track')?.srclang).toBe('en'));
  await choose('');
  expect(view.container.querySelector('track')).toBeNull();
  expect(fetchPreview).toHaveBeenCalledTimes(2);
});
