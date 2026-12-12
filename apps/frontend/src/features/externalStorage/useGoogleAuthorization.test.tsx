import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useGoogleAuthorization } from './useGoogleAuthorization';

const google = vi.hoisted(() => ({
  startGoogle: vi.fn(),
  cancelGoogle: vi.fn(),
  googleStatus: vi.fn(),
}));

vi.mock('./api', () => ({ externalStorageAPI: google }));

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.resetAllMocks();
});

it('closes the popup and stops polling when the administrator cancels', async () => {
  vi.useFakeTimers();
  google.startGoogle.mockResolvedValue({ state: 'draft', url: 'https://accounts.google.com/example' });
  google.cancelGoogle.mockResolvedValue(undefined);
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
  await act(async () => vi.advanceTimersByTimeAsync(1500));
  expect(await promise).toBe('storage_oauth_canceled');
  expect(result.current.authorizing).toBe(false);
  expect(google.cancelGoogle).toHaveBeenCalledExactlyOnceWith('draft');
  expect(google.googleStatus).toHaveBeenCalledTimes(1);
  expect(popup.close).toHaveBeenCalled();
});

it('cancels the server draft when start finishes after the user clicks cancel', async () => {
  let finishStart: (value: { state: string; url: string }) => void;
  google.startGoogle.mockReturnValue(new Promise(resolve => {
    finishStart = resolve;
  }));
  google.cancelGoogle.mockResolvedValue(undefined);
  const popup = { close: vi.fn(), location: { href: '' } } as unknown as Window;
  vi.spyOn(window, 'open').mockReturnValue(popup);
  const { result } = renderHook(useGoogleAuthorization);
  let promise: Promise<string> | undefined;
  act(() => {
    promise = result.current.authorize({ name: 'test' }).catch(error => error.message);
    result.current.cancel();
    result.current.cancel();
  });

  expect(google.cancelGoogle).not.toHaveBeenCalled();
  await act(async () => finishStart({ state: 'late-draft', url: 'https://accounts.google.com/example' }));
  expect(await promise).toBe('storage_oauth_canceled');
  expect(google.cancelGoogle).toHaveBeenCalledExactlyOnceWith('late-draft');
  expect(google.googleStatus).not.toHaveBeenCalled();
  expect(popup.location.href).toBe('');
});

it.each([
  ['storage_oauth_completed', 'storage_oauth_completed'],
  ['network error', 'storage_oauth_cancel_unconfirmed'],
])('reports the cancellation result for %s', async (response: string, expected: string) => {
  vi.useFakeTimers();
  google.startGoogle.mockResolvedValue({ state: 'draft', url: 'https://accounts.google.com/example' });
  google.cancelGoogle.mockRejectedValue(new Error(response));
  const popup = { close: vi.fn(), location: { href: '' } } as unknown as Window;
  vi.spyOn(window, 'open').mockReturnValue(popup);
  const { result } = renderHook(useGoogleAuthorization);
  let promise: Promise<string> | undefined;
  await act(async () => {
    promise = result.current.authorize({ connectionId: 1 }).catch(error => error.message);
  });
  await act(async () => {
    result.current.cancel();
    await vi.advanceTimersByTimeAsync(750);
  });
  expect(await promise).toBe(expected);
  expect(result.current.authorizing).toBe(false);
});
