import { act, render } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { fetchFilePreview } from '@/api/filePreview';
import type { FilePreviewResult } from '@/api/filePreview';
import FilePreview from './FilePreview';

vi.mock('@/api/filePreview', () => ({ fetchFilePreview: vi.fn() }));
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
