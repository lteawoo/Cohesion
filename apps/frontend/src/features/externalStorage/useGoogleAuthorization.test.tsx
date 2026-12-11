import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useGoogleAuthorization } from './useGoogleAuthorization';

const google = vi.hoisted(() => ({
  startGoogle: vi.fn(),
  googleStatus: vi.fn(),
}));

vi.mock('./api', () => ({ externalStorageAPI: google }));

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

it('closes the popup and stops polling when the administrator cancels', async () => {
  vi.useFakeTimers();
  google.startGoogle.mockResolvedValue({ state: 'draft', url: 'https://accounts.google.com/example' });
  google.googleStatus.mockResolvedValue({ ready: false });
  const popup = { close: vi.fn(), location: { href: '' } } as unknown as Window;
  vi.spyOn(window, 'open').mockReturnValue(popup);
  const { result } = renderHook(useGoogleAuthorization);
  let promise: Promise<string> | undefined;
  await act(async () => {
    promise = result.current.authorize({ name: 'test' }).catch(error => error.message);
  });
  expect(result.current.authorizing).toBe(true);
  expect(popup.location.href).toBe('https://accounts.google.com/example');
  await act(async () => vi.advanceTimersByTimeAsync(750));
  expect(google.googleStatus).toHaveBeenCalledTimes(1);

  act(() => result.current.cancel());
  expect(result.current.authorizing).toBe(false);
  await act(async () => vi.advanceTimersByTimeAsync(1500));
  expect(await promise).toBe('storage_oauth_canceled');
  expect(google.googleStatus).toHaveBeenCalledTimes(1);
  expect(popup.close).toHaveBeenCalled();
});
