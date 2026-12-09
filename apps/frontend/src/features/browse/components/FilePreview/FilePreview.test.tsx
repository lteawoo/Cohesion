import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { checkMediaPreview, fetchComicPage, fetchFilePreview } from '@/api/filePreview';
import type { FilePreviewResult } from '@/api/filePreview';
import { useViewerProgress, type FileProgress } from '../../hooks/useFileProgress';
import { recordFileOpen } from '@/api/recordFileOpen';
import FilePreview from './FilePreview';

const save = vi.hoisted(() => vi.fn());
vi.mock('../../hooks/useFileProgress', () => ({
  useViewerProgress: vi.fn(() => ({ ready: true, initial: null, save })),
}));

vi.mock('@/api/recordFileOpen', () => ({ recordFileOpen: vi.fn(async () => {}) }));

vi.mock('@/api/filePreview', () => ({ fetchFilePreview: vi.fn(), checkMediaPreview: vi.fn(), fetchComicPage: vi.fn() }));
vi.mock('react-i18next', async (importOriginal) => ({
  ...await importOriginal<typeof import('react-i18next')>(),
  useTranslation: () => ({ t: (key: string) => key }),
}));

if (typeof HTMLDialogElement.prototype.showModal !== 'function') {
    Object.defineProperties(HTMLDialogElement.prototype, {
      showModal: { configurable: true, value(this: HTMLDialogElement) { this.open = true; } },
      close: { configurable: true, value(this: HTMLDialogElement) { this.open = false; } },
    });
  }

const props = {
  file: { path: 'a.png', name: 'a.png', isDir: false, modTime: '', size: 2 },
  spaceId: 1,
  onNavigate: vi.fn(),
  onClose: vi.fn(),
  onDownload: vi.fn(),
};

afterEach(() => {
  vi.mocked(useViewerProgress).mockReturnValue({ ready: true, initial: null, save });
  vi.clearAllMocks();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('ignores a canceled response, displays only the current file, and frees its object URL on close', async () => {
  const createObjectURL = vi.fn(() => 'blob:current-preview');
  const revokeObjectURL = vi.fn();
  vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL, revokeObjectURL }));
  const blob = new Blob(['image'], { type: 'image/png' });
  let completeFirst!: (result: FilePreviewResult) => void;
  vi.mocked(fetchFilePreview)
    .mockReturnValueOnce(new Promise((resolve) => { completeFirst = resolve; }))
    .mockResolvedValueOnce({ kind: 'image', blob });

  const view = render(<FilePreview {...props} />);
  const signal = vi.mocked(fetchFilePreview).mock.calls[0][2];
  expect(view.getByText('filePreview.loading')).toBeTruthy();
  view.rerender(<FilePreview {...props} file={{ ...props.file, path: 'b.png', name: 'b.png' }} />);
  expect(signal.aborted).toBe(true);
  expect((await view.findByRole('img', { name: 'b.png' })).getAttribute('src')).toBe('blob:current-preview');

  await act(async () => completeFirst({ kind: 'image', blob }));
  expect(createObjectURL).toHaveBeenCalledTimes(1);
  expect(view.queryByRole('img', { name: 'a.png' })).toBeNull();
  view.unmount();
  expect(revokeObjectURL).toHaveBeenCalledWith('blob:current-preview');
});

it('turns comic pages by keyboard and swipe without opening neighboring files', async () => {
  const revokeObjectURL = vi.fn();
  vi.stubGlobal('URL', Object.assign(class extends URL {}, {
    createObjectURL: vi.fn().mockReturnValueOnce('blob:first').mockReturnValueOnce('blob:last'),
    revokeObjectURL,
  }));
  const preview = { kind: 'comic' as const, pageCount: 3, url: 'comic?revision=r' };
  vi.mocked(fetchFilePreview).mockResolvedValueOnce(preview);
  let finishSecond!: (result: Awaited<ReturnType<typeof fetchComicPage>>) => void;
  const image = { kind: 'image' as const, blob: new Blob(['page'], { type: 'image/jpeg' }) };
  vi.mocked(fetchComicPage).mockResolvedValueOnce(image)
    .mockReturnValueOnce(new Promise(resolve => { finishSecond = resolve; }))
    .mockResolvedValueOnce(image);
  const file = { ...props.file, name: 'book.CBZ', path: 'book.CBZ' };
  const view = render(<FilePreview {...props} file={file} previous={props.file} next={props.file} />);
  const first = await view.findByRole('img', { name: 'filePreview.comicPageLabel' });
  expect(first.getAttribute('src')).toBe('blob:first');
  expect(recordFileOpen).not.toHaveBeenCalled();
  act(() => { first.dispatchEvent(new Event('load')); });
  expect(recordFileOpen).toHaveBeenCalledExactlyOnceWith(1, file.path);
  expect(view.getByRole<HTMLButtonElement>('button', { name: 'filePreview.comicPreviousPage' }).disabled).toBe(true);
  const close = view.getByRole('button', { name: 'filePreview.close' });
  const press = (key: string, shiftKey = false) => act(() => {
    close.dispatchEvent(new KeyboardEvent('keydown', { key, shiftKey, bubbles: true }));
  });
  press('ArrowRight', true);
  expect(fetchComicPage).toHaveBeenCalledTimes(1);
  press('ArrowRight');
  const secondSignal = vi.mocked(fetchComicPage).mock.calls[1][1];
  expect(view.getByText('2 / 3')).toBeTruthy();
  expect(revokeObjectURL).toHaveBeenCalledWith('blob:first');
  const stage = view.getByRole('dialog').querySelector('.image-viewer-stage')!;
  act(() => {
    stage.dispatchEvent(Object.assign(new Event('touchstart', { bubbles: true }), { touches: [{ clientX: 200, clientY: 50 }] }));
    stage.dispatchEvent(Object.assign(new Event('touchend', { bubbles: true }), { touches: [], changedTouches: [{ clientX: 100, clientY: 58 }] }));
  });
  expect(secondSignal.aborted).toBe(true);
  await act(async () => finishSecond(image));
  const last = await view.findByRole('img', { name: 'filePreview.comicPageLabel' });
  expect(last.getAttribute('src')).toBe('blob:last');
  act(() => { last.dispatchEvent(new Event('load')); });
  expect(recordFileOpen).toHaveBeenCalledOnce();
  expect(save).toHaveBeenCalledExactlyOnceWith('page', 3, 3);
  expect(view.getByRole<HTMLButtonElement>('button', { name: 'filePreview.comicNextPage' }).disabled).toBe(true);
  press('ArrowRight');
  expect(fetchComicPage).toHaveBeenCalledTimes(3);
  for (const page of [1, 2, 3]) {
    expect(fetchComicPage).toHaveBeenNthCalledWith(page, preview.url + '&page=' + page, expect.any(AbortSignal));
  }
  expect(props.onNavigate).not.toHaveBeenCalled();
  press('Escape');
  expect(props.onClose).toHaveBeenCalledOnce();
  view.unmount();
  expect(revokeObjectURL).toHaveBeenCalledWith('blob:last');
});

it('keeps focus in the comic when fitted page controls are disabled during the next request', async () => {
  vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: () => 'blob:page', revokeObjectURL: vi.fn() }));
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'comic', pageCount: 3, url: 'book' });
  const image = { kind: 'image' as const, blob: new Blob(['page'], { type: 'image/png' }) };
  vi.mocked(fetchComicPage).mockResolvedValueOnce(image)
    .mockReturnValueOnce(new Promise(() => {})).mockResolvedValueOnce(image);
  const file = { ...props.file, name: 'comic.cbz', path: 'comic.cbz' };
  const view = render(<FilePreview {...props} file={file} />);
  const first = await view.findByRole('img', { name: 'filePreview.comicPageLabel' });
  act(() => { first.dispatchEvent(new Event('load')); });
  const user = userEvent.setup();
  await user.click(view.getByRole('button', { name: 'filePreview.imageZoomIn' }));
  const fit = view.getByRole('button', { name: 'filePreview.imageFit' });
  await user.click(fit);
  expect(document.activeElement).toBe(fit);
  await user.keyboard('{ArrowRight}');
  expect(view.getByText('2 / 3')).toBeTruthy();
  expect(document.activeElement).toBe(view.getByRole('group', { name: file.name }));
  await user.keyboard('{ArrowRight}');
  expect(view.getByText('3 / 3')).toBeTruthy();
  await user.keyboard('{Escape}');
  expect(props.onClose).toHaveBeenCalledOnce();
});

it('explains an empty comic without requesting an image', async () => {
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'comic', pageCount: 0, url: 'comic?revision=r' });
  const view = render(<FilePreview {...props} file={{ ...props.file, name: 'empty.cbz' }} />);
  expect(await view.findByText('filePreview.comicEmpty')).toBeTruthy();
  expect(fetchComicPage).not.toHaveBeenCalled();
});

it('displays markup as selectable text and hides download when access is denied', async () => {
  const text = '<img src=x onerror="alert(1)"><script>unsafe</script>';
  vi.mocked(fetchFilePreview)
    .mockResolvedValueOnce({ kind: 'text', text })
    .mockResolvedValueOnce({ kind: 'forbidden' });

  const view = render(<FilePreview {...props} />);
  expect((await view.findByText(text)).tagName).toBe('PRE');
  expect(recordFileOpen).toHaveBeenCalledExactlyOnceWith(1, props.file.path);
  expect(view.getByRole('dialog').querySelector('pre img, pre script')).toBeNull();
  view.rerender(<FilePreview {...props} file={{ ...props.file, path: 'forbidden.txt', name: 'forbidden.txt' }} />);
  expect(await view.findByText('filePreview.forbidden')).toBeTruthy();
  expect(recordFileOpen).toHaveBeenCalledOnce();
  expect(view.queryByRole('button', { name: 'folderContent.download' })).toBeNull();
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'text', text });
  view.rerender(<FilePreview {...props} />);
  await view.findByText(text);
  expect(recordFileOpen).toHaveBeenCalledTimes(2);
  expect(props.onDownload).not.toHaveBeenCalled();
});

it('navigates the folder preview using arrow keys without capturing keys outside the preview', async () => {
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'text', text: 'Current file' });
  const previous = { ...props.file, path: 'previous.txt' };
  const next = { ...props.file, path: 'next.txt' };
  const view = render(<><input aria-label="Outside preview" /><FilePreview {...props} previous={previous} next={next} /></>);
  const close = view.getByRole('button', { name: 'filePreview.close' });
  const body = await view.findByRole('region', { name: props.file.name });

  act(() => {
    close.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
    body.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    close.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', ctrlKey: true, bubbles: true }));
    view.getByLabelText('Outside preview').dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
  });

  expect(props.onNavigate.mock.calls).toEqual([[previous.path], [next.path]]);
});

it.each(['forbidden', 'missing'])('rechecks a same-path file after rapid space changes and handles %s', async (kind: 'forbidden' | 'missing') => {
  let finishOtherSpace!: (result: FilePreviewResult) => void;
  vi.mocked(fetchFilePreview)
    .mockResolvedValueOnce({ kind: 'text', text: 'Previously visible content' })
    .mockReturnValueOnce(new Promise((resolve) => { finishOtherSpace = resolve; }))
    .mockResolvedValueOnce({ kind });

  const view = render(<FilePreview {...props} />);
  expect(await view.findByText('Previously visible content')).toBeTruthy();
  view.rerender(<FilePreview {...props} spaceId={2} />);
  expect(view.queryByText('Previously visible content')).toBeNull();
  view.rerender(<FilePreview {...props} />);
  expect(view.queryByText('Previously visible content')).toBeNull();
  expect((view.getByRole('button', { name: 'folderContent.download' }) as HTMLButtonElement).disabled).toBe(true);

  await act(async () => finishOtherSpace({ kind: 'text', text: 'Canceled response' }));
  expect(await view.findByText(`filePreview.${kind}`)).toBeTruthy();
  expect(view.queryByText('Canceled response')).toBeNull();
  expect(view.queryByRole('button', { name: 'folderContent.download' })).toBeNull();
});

it('shares manual playback controls between video and audio and stops old media on navigation and close', async () => {
  const user = userEvent.setup();
  const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
  const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  const videoUrl = '/api/spaces/1/preview?path=portrait.mp4';
  const audioUrl = '/api/spaces/1/preview?path=recording.mp3';
  vi.mocked(fetchFilePreview)
    .mockResolvedValueOnce({ kind: 'video', url: videoUrl })
    .mockResolvedValueOnce({ kind: 'audio', url: audioUrl });

  const view = render(<FilePreview {...props} file={{ ...props.file, path: 'portrait.mp4', name: 'portrait.mp4' }} />);
  const video = await view.findByLabelText('filePreview.videoPlayer') as HTMLVideoElement;
  expect(view.getByRole('dialog', { name: 'portrait.mp4' }).contains(video)).toBe(true);
  expect(view.container.querySelector('.file-preview-header')).toBeNull();
  expect(video.tagName).toBe('VIDEO');
  expect(video.getAttribute('src')).toBe(videoUrl);
  expect(video.controls).toBe(false);
  expect(view.getByRole('button', { name: 'filePreview.playVideo' })).toBeTruthy();
  expect(view.getByRole('slider', { name: 'filePreview.seekVideo' })).toBeTruthy();
  expect(video.autoplay).toBe(false);
  expect(video.playsInline).toBe(true);
  expect(video.preload).toBe('metadata');
  expect(recordFileOpen).not.toHaveBeenCalled();
  act(() => { video.dispatchEvent(new Event('loadeddata')); });
  expect(recordFileOpen).toHaveBeenCalledExactlyOnceWith(1, 'portrait.mp4');

  view.rerender(<FilePreview {...props} file={{ ...props.file, path: 'recording.mp3', name: 'recording.mp3' }} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer') as HTMLAudioElement;
  expect(view.getByRole('dialog', { name: 'recording.mp3' }).contains(audio)).toBe(true);
  expect(view.getAllByRole('heading', { name: 'recording.mp3' })).toHaveLength(1);
  expect(audio.tagName).toBe('AUDIO');
  expect(audio.getAttribute('src')).toBe(audioUrl);
  expect(audio.controls).toBe(false);
  expect(audio.autoplay).toBe(false);
  act(() => { audio.dispatchEvent(new Event('loadeddata')); });
  act(() => { audio.dispatchEvent(new Event('playing')); });
  expect(recordFileOpen).toHaveBeenNthCalledWith(2, 1, 'recording.mp3');
  expect(recordFileOpen).toHaveBeenCalledTimes(2);
  expect(play).not.toHaveBeenCalled();
  await user.click(view.getByRole('button', { name: 'filePreview.playVideo' }));
  expect(play.mock.contexts).toEqual([audio]);

  Object.defineProperty(audio, 'duration', { value: 90 });
  act(() => audio.dispatchEvent(new Event('durationchange')));
  const setSlider = (name: string, value: string) => {
    const slider = view.getByRole('slider', { name });
    // Use the native setter so React observes the browser's input change.
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(slider, value);
    act(() => slider.dispatchEvent(new Event('input', { bubbles: true })));
  };
  setSlider('filePreview.seekVideo', '30');
  expect(audio.currentTime).toBe(30);
  setSlider('filePreview.videoVolume', '0.4');
  expect(audio.volume).toBe(0.4);
  await user.click(view.getByRole('button', { name: 'filePreview.muteVideo' }));
  expect(audio.muted).toBe(true);
  expect(view.queryByRole('button', { name: 'filePreview.fullscreen' })).toBeNull();
  await user.click(view.getByRole('button', { name: 'filePreview.playerSettings' }));
  await user.selectOptions(view.getByRole('combobox', { name: 'filePreview.playbackSpeed' }), '1.5');
  expect(audio.playbackRate).toBe(1.5);

  expect(video.isConnected).toBe(false);
  expect(video.hasAttribute('src')).toBe(false);
  expect(pause.mock.contexts).toEqual([video]);
  expect(load.mock.contexts).toEqual([video]);

  view.unmount();
  expect(audio.hasAttribute('src')).toBe(false);
  expect(pause.mock.contexts).toEqual([video, audio]);
  expect(load.mock.contexts).toEqual([video, audio]);
});

it('keeps the file title and actions when playback is unavailable', async () => {
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({
    kind: 'audio',
    url: '/preview',
    profile: { kind: 'audio', duration: 10, originalMime: '', edge: 0, qualities: [], revision: '1' },
  });
  const view = render(<FilePreview {...props} file={{ ...props.file, path: 'recording.flac', name: 'recording.flac' }} />);

  await view.findByText('filePreview.toolsUnavailable');
  expect(view.getByRole('dialog', { name: 'recording.flac' })).toBeTruthy();
  expect(view.getByRole('heading', { name: 'recording.flac' })).toBeTruthy();
  expect(view.queryByRole('button', { name: 'filePreview.playVideo' })).toBeNull();
  act(() => view.getByRole('button', { name: 'folderContent.download' }).click());
  expect(props.onDownload).toHaveBeenCalledOnce();
  expect(view.getByRole('button', { name: 'filePreview.next' })).toBeTruthy();
});

it.each(['mediaError', 'forbidden', 'missing'] as const)(
  'stops the player and shows %s on a playback failure', async (kind: 'mediaError' | 'forbidden' | 'missing') => {
    vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
    const url = '/api/spaces/1/preview?path=recording.wav';
    vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url });
    vi.mocked(checkMediaPreview).mockResolvedValueOnce({ kind: kind === 'mediaError' ? 'ready' : kind });

    const view = render(<FilePreview {...props} />);
    const audio = await view.findByLabelText('filePreview.audioPlayer');
    act(() => view.getByRole('button', { name: 'filePreview.playerSettings' }).click());
    act(() => { audio.dispatchEvent(new Event('error')); });
    expect((view.getByRole('button', { name: 'folderContent.download' }) as HTMLButtonElement).disabled).toBe(true);
    expect(await view.findByText(`filePreview.${kind}`)).toBeTruthy();
    expect(recordFileOpen).not.toHaveBeenCalled();
    expect(audio.hasAttribute('src')).toBe(false);
    expect(checkMediaPreview).toHaveBeenCalledExactlyOnceWith(url, expect.any(AbortSignal), expect.any(Function));

    const download = view.queryByRole('button', { name: 'folderContent.download' });
    if (kind === 'mediaError') {
      expect(download).toBeTruthy();
      download?.click();
      expect(props.onDownload).toHaveBeenCalledTimes(1);
    } else {
      expect(download).toBeNull();
      expect(props.onDownload).not.toHaveBeenCalled();
    }
  },
);

it('aborts an in-flight media diagnosis when navigating away', async () => {
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  const url = '/api/spaces/1/preview?path=recording.wav';
  vi.mocked(fetchFilePreview)
    .mockResolvedValueOnce({ kind: 'audio', url })
    .mockResolvedValueOnce({ kind: 'text', text: 'Next file' });
  let finishDiagnosis!: (diagnosis: { kind: 'forbidden' }) => void;
  vi.mocked(checkMediaPreview).mockReturnValueOnce(new Promise((resolve) => { finishDiagnosis = resolve; }));

  const view = render(<FilePreview {...props} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer');
  act(() => { audio.dispatchEvent(new Event('error')); });
  const signal = vi.mocked(checkMediaPreview).mock.calls[0][1];
  view.rerender(<FilePreview {...props} file={{ ...props.file, path: 'next.txt', name: 'next.txt' }} />);

  expect(signal.aborted).toBe(true);
  await act(async () => finishDiagnosis({ kind: 'forbidden' }));
  expect(await view.findByText('Next file')).toBeTruthy();
  expect(view.queryByText('filePreview.forbidden')).toBeNull();
});

it.each([['playing', 60], ['paused', 60], ['playing', NaN]])('recovers a %s player with duration %s after its Range request loses the session', async (state: string, duration: number) => {
  const { checkMediaPreview: checkAccess } = await vi.importActual<typeof import('@/api/filePreview')>('@/api/filePreview');
  const url = '/api/spaces/1/preview?path=recording.wav';
  const fetch = vi.fn<typeof globalThis.fetch>();
  vi.stubGlobal('fetch', fetch);
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url });
  vi.mocked(checkMediaPreview).mockImplementationOnce(checkAccess);
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockRejectedValue(new DOMException('Blocked', 'NotAllowedError'));
  const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(function (this: HTMLMediaElement) {
    this.currentTime = 0;
  });

  const view = render(<FilePreview {...props} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer') as HTMLAudioElement;
  fetch
    .mockResolvedValueOnce(new Response(null, { status: 401 }))
    .mockImplementationOnce(async () => {
      expect(audio.hasAttribute('src')).toBe(false);
      return new Response(null, { status: 204 });
    })
    .mockResolvedValueOnce(new Response(null, { status: 200 }));
  Object.defineProperty(audio, 'duration', { value: duration });
  await act(async () => {
    audio.dispatchEvent(new Event('play'));
    if (state === 'paused') audio.dispatchEvent(new Event('pause'));
    audio.currentTime = 35;
    audio.dispatchEvent(new Event('seeking'));
    if (state === 'playing') {
      audio.dispatchEvent(new Event('error'));
    } else {
      // Some browsers report seeked even when the requested range remains unavailable.
      Object.defineProperty(audio, 'buffered', { value: { length: 1, start: () => 0, end: () => 2 } });
      audio.dispatchEvent(new Event('seeked'));
      audio.dispatchEvent(new Event('stalled'));
    }
  });

  expect(fetch.mock.calls.map(([path, options]: Parameters<typeof globalThis.fetch>) => [path, options?.method])).toEqual([
    [url, 'HEAD'],
    ['/api/auth/refresh', 'POST'],
    [url, 'HEAD'],
  ]);
  expect(load).toHaveBeenCalledTimes(1);
  expect(audio.currentTime).toBe(0);
  expect(audio.getAttribute('src')).toBe(url);
  await act(async () => { audio.dispatchEvent(new Event('loadedmetadata')); });
  expect(audio.currentTime).toBe(Number.isFinite(duration) ? 35 : 0);
  expect(play).toHaveBeenCalledTimes(state === 'playing' ? 1 : 0);
  expect(view.queryByText('filePreview.mediaError')).toBeNull();
  view.unmount();
});

it('rechecks an error that arrives during a successful stall diagnosis', async () => {
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url: '/preview' });
  let finishStallCheck!: (status: { kind: 'ready' }) => void;
  vi.mocked(checkMediaPreview)
    .mockReturnValueOnce(new Promise((resolve) => { finishStallCheck = resolve; }))
    .mockResolvedValueOnce({ kind: 'forbidden' });

  const view = render(<FilePreview {...props} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer');
  act(() => {
    audio.dispatchEvent(new Event('waiting'));
    audio.dispatchEvent(new Event('error'));
  });
  expect(checkMediaPreview).toHaveBeenCalledTimes(1);
  await act(async () => finishStallCheck({ kind: 'ready' }));

  expect(checkMediaPreview).toHaveBeenCalledTimes(2);
  expect(await view.findByText('filePreview.forbidden')).toBeTruthy();
});

it('skips diagnoses near the end of a fully buffered media track', async () => {
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url: '/preview' });
  const view = render(<FilePreview {...props} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer') as HTMLAudioElement;
  Object.defineProperties(audio, {
    duration: { value: 10 },
    buffered: { value: { length: 1, start: () => 0, end: () => 9.98 } },
  });
  audio.currentTime = 9.9;

  act(() => {
    audio.dispatchEvent(new Event('play'));
    audio.dispatchEvent(new Event('waiting'));
    audio.dispatchEvent(new Event('stalled'));
  });

  expect(checkMediaPreview).not.toHaveBeenCalled();
});

it('does not reload again when recovery fails before the player becomes ready', async () => {
  const { checkMediaPreview: checkAccess } = await vi.importActual<typeof import('@/api/filePreview')>('@/api/filePreview');
  const url = '/api/spaces/1/preview?path=recording.wav';
  const replies = [401, 204, 200, 401, 204, 200].map((status) => new Response(null, { status }));
  vi.stubGlobal('fetch', vi.fn(async () => replies.shift()));
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url });
  vi.mocked(checkMediaPreview).mockImplementationOnce(checkAccess).mockImplementationOnce(checkAccess);
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});

  const view = render(<FilePreview {...props} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer');
  await act(async () => { audio.dispatchEvent(new Event('error')); });
  expect(load).toHaveBeenCalledTimes(1);

  await act(async () => { audio.dispatchEvent(new Event('error')); });
  expect(await view.findByText('filePreview.mediaError')).toBeTruthy();
  expect(replies).toHaveLength(0);
  expect(audio.hasAttribute('src')).toBe(false);
  expect(load).toHaveBeenCalledTimes(3); // Stop both expired requests, then release the element.
});

it('probes each unbuffered seek once and skips seeks within the buffered range', async () => {
  const url = '/api/spaces/1/preview?path=recording.wav';
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url });
  vi.mocked(checkMediaPreview).mockResolvedValue({ kind: 'ready' });
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  const view = render(<FilePreview {...props} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer') as HTMLAudioElement;
  Object.defineProperty(audio, 'buffered', { value: { length: 1, start: () => 0, end: () => 10 } });

  await act(async () => {
    audio.currentTime = 5;
    audio.dispatchEvent(new Event('seeking'));
  });
  expect(checkMediaPreview).not.toHaveBeenCalled();

  await act(async () => {
    audio.currentTime = 35;
    audio.dispatchEvent(new Event('seeking'));
  });
  await act(async () => {
    audio.dispatchEvent(new Event('waiting'));
    audio.dispatchEvent(new Event('stalled'));
  });
  expect(checkMediaPreview).toHaveBeenCalledTimes(1);
  view.unmount();
});

it.each([['stalled', 10], ['waiting', 5.1]])(
  'rechecks a %s stream once when its older range is still buffered', async (event: string, bufferedEnd: number) => {
    const url = '/api/spaces/1/preview?path=recording.wav';
    vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url });
    vi.mocked(checkMediaPreview).mockResolvedValue({ kind: 'ready' });
    vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
    const view = render(<FilePreview {...props} />);
    const audio = await view.findByLabelText('filePreview.audioPlayer') as HTMLAudioElement;
    Object.defineProperty(audio, 'buffered', { value: { length: 1, start: () => 0, end: () => bufferedEnd } });
    audio.currentTime = 5;
    await act(async () => {
      audio.dispatchEvent(new Event('play'));
      audio.dispatchEvent(new Event(event));
    });
    expect(checkMediaPreview).toHaveBeenCalledTimes(1);
    await act(async () => { audio.dispatchEvent(new Event('stalled')); });
    expect(checkMediaPreview).toHaveBeenCalledTimes(1);
    view.unmount();
  },
);

it('retries a rejected source-quality MKV stream at a compatible resolution and preserves the seek position', async () => {
  vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockImplementation((type: string) =>
    type === 'application/vnd.apple.mpegurl' ? 'probably' : '');
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({
    kind: 'video',
    url: '/api/spaces/1/preview?path=movie.mkv',
    profile: { kind: 'video', duration: 20, edge: 1080, originalMime: '', compatible: 'remux', qualities: [1080, 720], revision: 'r' },
  });
  const view = render(<FilePreview {...props} />);
  const source = await view.findByLabelText<HTMLVideoElement>('filePreview.videoPlayer');
  expect(source.src).toContain('quality=source');
  expect(view.getByRole('status', { name: 'filePreview.buffering' }).textContent).toBe('');
  act(() => { source.dispatchEvent(new Event('canplay')); });
  expect(view.queryByRole('status', { name: 'filePreview.buffering' })).toBeNull();
  act(() => { source.currentTime = 9; source.dispatchEvent(new Event('error')); });
  const converted = await view.findByLabelText<HTMLVideoElement>('filePreview.videoPlayer');
  expect(source.isConnected).toBe(false);
  expect(converted.src).toContain('quality=1080&start=9');
  expect(view.getByRole('status', { name: 'filePreview.buffering' })).toBeTruthy();
  act(() => { converted.dispatchEvent(new Event('error')); });
  expect(await view.findByText('filePreview.mediaError')).toBeTruthy();
  expect(view.queryByRole('status', { name: 'filePreview.buffering' })).toBeNull();
});

it('shows the stream spinner during playback waits and hides it on resume or pause', async () => {
  vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('probably');
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({
    kind: 'video', url: '/preview?path=movie.mkv',
    profile: { kind: 'video', duration: 20, edge: 720, originalMime: '', compatible: 'remux', qualities: [720], revision: 'r' },
  });
  const view = render(<FilePreview {...props} />);
  const video = await view.findByLabelText<HTMLVideoElement>('filePreview.videoPlayer');
  const paused = vi.spyOn(video, 'paused', 'get');
  const spinner = () => view.queryByRole('status', { name: 'filePreview.buffering' });
  const dispatch = (name: string) => act(() => video.dispatchEvent(new Event(name)));

  dispatch('pause');
  expect(spinner()).toBeTruthy();
  dispatch('canplay');
  paused.mockReturnValue(true);
  dispatch('waiting');
  expect(spinner()).toBeNull();
  paused.mockReturnValue(false);
  dispatch('waiting');
  expect(spinner()).toBeTruthy();
  dispatch('playing');
  expect(spinner()).toBeNull();
  dispatch('waiting');
  paused.mockReturnValue(true);
  dispatch('pause');
  expect(spinner()).toBeNull();
});

it.each(['original', 'source'] as const)('restores paused video on %s and clears the finished position', async (quality: 'original' | 'source') => {
  const initial: FileProgress = { kind: 'video', position: 37, total: 100 };
  vi.mocked(useViewerProgress).mockReturnValue({ ready: false, initial: null, save });
  const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue();
  vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('probably');
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  vi.mocked(fetchFilePreview).mockResolvedValueOnce({
    kind: 'video', url: '/preview?path=movie.mp4',
    profile: { kind: 'video', originalMime: quality === 'original' ? 'video/mp4' : '', duration: 100,
      edge: 1080, revision: '1', compatible: 'remux', qualities: [720] },
  });
  const file = { ...props.file, name: 'movie.mp4', path: 'movie.mp4' };
  const view = render(<FilePreview {...props} file={file} />);
  await act(async () => {});
  expect(view.queryByLabelText('filePreview.videoPlayer')).toBeNull();
  vi.mocked(useViewerProgress).mockReturnValue({ ready: true, initial, save });
  view.rerender(<FilePreview {...props} file={file} />);
  const video = await view.findByLabelText<HTMLVideoElement>('filePreview.videoPlayer');
  if (quality === 'source') expect(video.src).toContain('start=37');
  Object.defineProperties(video, { duration: { value: 100 }, readyState: { value: 4 } });
  act(() => video.dispatchEvent(new Event('loadedmetadata')));
  expect(video.currentTime).toBe(37);
  expect(play).not.toHaveBeenCalled();
  expect(save).not.toHaveBeenCalled();
  act(() => {
    video.currentTime = 45;
    video.dispatchEvent(new Event('timeupdate'));
    window.dispatchEvent(new Event('pagehide'));
  });
  expect(save).toHaveBeenLastCalledWith('video', 45, 100);
  await userEvent.click(view.getByRole('button', { name: 'filePreview.startOver' }));
  expect(video.currentTime).toBe(0);
  expect(play).toHaveBeenCalledOnce();
  act(() => {
    video.currentTime = 60;
    video.dispatchEvent(new Event('pause'));
    video.currentTime = 100;
    video.dispatchEvent(new Event('ended'));
  });
  expect(save).toHaveBeenLastCalledWith('video', 0, 100);
  view.unmount();
  expect(save).toHaveBeenLastCalledWith('video', 0, 100);
});

it('writes a playing position periodically and flushes the latest position when navigating away', async () => {
  const clock = vi.spyOn(Date, 'now').mockReturnValue(100_000);
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  vi.mocked(fetchFilePreview)
    .mockResolvedValueOnce({ kind: 'video', url: '/preview?path=movie.mp4' })
    .mockResolvedValueOnce({ kind: 'text', text: '' });
  const file = { ...props.file, name: 'movie.mp4', path: 'movie.mp4' };
  const view = render(<FilePreview {...props} file={file} />);
  const video = await view.findByLabelText<HTMLVideoElement>('filePreview.videoPlayer');
  Object.defineProperties(video, { duration: { value: 200 }, readyState: { value: 4 } });
  act(() => {
    video.dispatchEvent(new Event('loadedmetadata'));
    video.currentTime = 5;
    video.dispatchEvent(new Event('timeupdate'));
  });
  expect(save).not.toHaveBeenCalled();
  clock.mockReturnValue(110_000);
  act(() => {
    video.currentTime = 10;
    video.dispatchEvent(new Event('timeupdate'));
    video.currentTime = 12;
    video.dispatchEvent(new Event('timeupdate'));
  });
  expect(save).toHaveBeenCalledExactlyOnceWith('video', 10, 200);
  view.rerender(<FilePreview {...props} file={{ ...file, name: 'next.txt', path: 'next.txt' }} />);
  expect(save).toHaveBeenLastCalledWith('video', 12, 200);
});
