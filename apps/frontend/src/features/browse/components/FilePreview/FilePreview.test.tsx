import { act, render } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { fetchFilePreview, fetchMediaPreviewError } from '@/api/filePreview';
import type { FilePreviewResult } from '@/api/filePreview';
import FilePreview from './FilePreview';

vi.mock('@/api/filePreview', () => ({ fetchFilePreview: vi.fn(), fetchMediaPreviewError: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

const props = {
  file: { path: 'a.png', name: 'a.png', isDir: false, modTime: '', size: 2 },
  spaceId: 1,
  mobile: false,
  onNavigate: vi.fn(),
  onClose: vi.fn(),
  onDownload: vi.fn(),
};

afterEach(() => {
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

it('displays markup as selectable text and hides download when access is denied', async () => {
  const text = '<img src=x onerror="alert(1)"><script>unsafe</script>';
  vi.mocked(fetchFilePreview)
    .mockResolvedValueOnce({ kind: 'text', text })
    .mockResolvedValueOnce({ kind: 'forbidden' });

  const view = render(<FilePreview {...props} />);
  expect((await view.findByText(text)).tagName).toBe('PRE');
  expect(view.container.querySelector('.file-preview-text img, script')).toBeNull();
  view.rerender(<FilePreview {...props} file={{ ...props.file, path: 'forbidden.txt', name: 'forbidden.txt' }} />);
  expect(await view.findByText('filePreview.forbidden')).toBeTruthy();

  expect(view.queryByRole('button', { name: 'folderContent.download' })).toBeNull();
  expect(props.onDownload).not.toHaveBeenCalled();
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

it('uses native controls without autoplay and stops old media on file navigation and close', async () => {
  const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  const videoUrl = '/api/spaces/1/preview?path=portrait.mp4';
  const audioUrl = '/api/spaces/1/preview?path=recording.mp3';
  vi.mocked(fetchFilePreview)
    .mockResolvedValueOnce({ kind: 'video', url: videoUrl })
    .mockResolvedValueOnce({ kind: 'audio', url: audioUrl });

  const view = render(<FilePreview {...props} file={{ ...props.file, path: 'portrait.mp4', name: 'portrait.mp4' }} />);
  const video = await view.findByLabelText('filePreview.videoPlayer') as HTMLVideoElement;
  expect(video.tagName).toBe('VIDEO');
  expect(video.getAttribute('src')).toBe(videoUrl);
  expect(video.controls).toBe(true);
  expect(video.autoplay).toBe(false);
  expect(video.playsInline).toBe(true);
  expect(video.preload).toBe('metadata');

  view.rerender(<FilePreview {...props} file={{ ...props.file, path: 'recording.mp3', name: 'recording.mp3' }} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer') as HTMLAudioElement;
  expect(audio.tagName).toBe('AUDIO');
  expect(audio.getAttribute('src')).toBe(audioUrl);
  expect(audio.controls).toBe(true);
  expect(audio.autoplay).toBe(false);
  expect(video.isConnected).toBe(false);
  expect(video.hasAttribute('src')).toBe(false);
  expect(pause.mock.contexts).toEqual([video]);
  expect(load.mock.contexts).toEqual([video]);

  view.unmount();
  expect(audio.hasAttribute('src')).toBe(false);
  expect(pause.mock.contexts).toEqual([video, audio]);
  expect(load.mock.contexts).toEqual([video, audio]);
});

it.each(['mediaError', 'forbidden', 'missing'] as const)(
  'stops the player and shows %s on a playback failure', async (kind: 'mediaError' | 'forbidden' | 'missing') => {
    vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
    const url = '/api/spaces/1/preview?path=recording.wav';
    vi.mocked(fetchFilePreview).mockResolvedValueOnce({ kind: 'audio', url });
    vi.mocked(fetchMediaPreviewError).mockResolvedValueOnce({ kind });

    const view = render(<FilePreview {...props} />);
    const audio = await view.findByLabelText('filePreview.audioPlayer');
    act(() => { audio.dispatchEvent(new Event('error')); });
    expect((view.getByRole('button', { name: 'folderContent.download' }) as HTMLButtonElement).disabled).toBe(true);
    expect(audio.hasAttribute('src')).toBe(false);
    expect(await view.findByText(`filePreview.${kind}`)).toBeTruthy();
    expect(fetchMediaPreviewError).toHaveBeenCalledExactlyOnceWith(url, expect.any(AbortSignal));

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
  vi.mocked(fetchMediaPreviewError).mockReturnValueOnce(new Promise((resolve) => { finishDiagnosis = resolve; }));

  const view = render(<FilePreview {...props} />);
  const audio = await view.findByLabelText('filePreview.audioPlayer');
  act(() => { audio.dispatchEvent(new Event('error')); });
  const signal = vi.mocked(fetchMediaPreviewError).mock.calls[0][1];
  view.rerender(<FilePreview {...props} file={{ ...props.file, path: 'next.txt', name: 'next.txt' }} />);

  expect(signal.aborted).toBe(true);
  await act(async () => finishDiagnosis({ kind: 'forbidden' }));
  expect(await view.findByText('Next file')).toBeTruthy();
  expect(view.queryByText('filePreview.forbidden')).toBeNull();
});
