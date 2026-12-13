import { act, cleanup, renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@/api/client';
import { AuthContext } from '@/features/auth/context';
import { useFileProgress, useViewerProgress, type ProgressFile } from './useFileProgress';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
const fetcher = vi.mocked(apiFetch);
const calls = (): Parameters<typeof apiFetch>[] => fetcher.mock.calls;
let account = 12;
function auth({ children }: { children: ReactNode }) {
  const user = { id: account, username: 'reader', role: 'user', nickname: '', permissions: ['file.read'] };
  return <AuthContext.Provider value={{ user, isLoading: false, login: vi.fn(), logout: vi.fn(), refreshSession: vi.fn() }}>
    {children}
  </AuthContext.Provider>;
}
const file = { spaceId: 3, path: 'A/film.mkv', size: 50, modTime: '2026-12-04T09:00:00.123456789+09:00' };
const at = (position: number) => ({ kind: 'video' as const, position, total: 60 });
const payload = (init?: RequestInit) => JSON.parse(String(init?.body));
function deferred<T>() {
  let resolve!: (result: T) => void;
  const promise = new Promise<T>(done => { resolve = done; });
  return { promise, resolve };
}
afterEach(() => {
  cleanup();
  fetcher.mockReset();
  account = 12;
});

it('batches only requested identities and shares simultaneous reads across views', async () => {
  const files = Array.from({ length: 203 }, (_, index) => ({ ...file, path: String(index) }));
  const finish = deferred<void>();
  fetcher.mockImplementation(async (_: RequestInfo | URL, init?: RequestInit) => {
    const items = payload(init).files.map((item: ProgressFile) => ({
      ...item, modTime: '2026-12-04T00:00:00.123456789Z', ...at(10),
    }));
    await finish.promise;
    return Response.json({ items, revision: payload(init).viewer ? 'source-r1' : undefined });
  });
  const shelf = renderHook(() => useFileProgress([...files, files[0]]), { wrapper: auth });
  const viewer = renderHook(() => useViewerProgress(3, files[10], true), { wrapper: auth });
  expect(calls().map(([, init]) => payload(init).files.length)).toEqual([100, 100, 3, 1]);
  expect(viewer.result.current.ready).toBe(false);
  await act(async () => finish.resolve());
  expect(shelf.result.current(3, '10')).toEqual(at(10));
  expect(shelf.result.current(9, '10')).toBeUndefined();
  expect(viewer.result.current.initial).toEqual(at(10));
  shelf.rerender();
  expect(fetcher).toHaveBeenCalledTimes(4);
});

it('returns the latest position to lists immediately and keeps one stable initial snapshot per open', async () => {
  let server = 13;
  const read = deferred<Response>();
  fetcher.mockImplementation(async (_: RequestInfo | URL, init?: RequestInit) => {
    if (init?.method === 'PUT') return new Response(null, { status: 204 });
    return Response.json({ items: [{ ...file, ...at(server) }], revision: payload(init).viewer ? 'source-r1' : undefined });
  });
  const view = renderHook(() => {
    const lookup = useFileProgress([file]);
    return { lookup, viewer: useViewerProgress(3, file, true) };
  }, { wrapper: auth });
  await act(async () => {});
  expect(view.result.current.viewer.ready).toBe(true);
  expect(view.result.current.viewer.initial).toEqual(at(13));
  const save = view.result.current.viewer.save;
  fetcher.mockImplementationOnce(() => read.promise);
  act(() => window.dispatchEvent(new Event('focus')));
  await act(async () => save('video', 25, 60));
  await act(async () => read.resolve(Response.json({ items: [{ ...file, ...at(13) }] })));
  expect(view.result.current.lookup(3, file.path)).toEqual(at(25));
  expect(view.result.current.viewer.initial).toEqual(at(13));
  expect(view.result.current.viewer.save).toBe(save);
  server = 34;
  await act(async () => window.dispatchEvent(new Event('focus')));
  expect(view.result.current.lookup(3, file.path)).toEqual(at(34));
  expect(view.result.current.viewer.initial).toEqual(at(13));
});

it('serializes writes per file and coalesces superseded positions through completion', async () => {
  const first = deferred<Response>();
  fetcher.mockImplementation(async (_: RequestInfo | URL, init?: RequestInit) => {
    if (init?.method === 'PUT' && payload(init).position === 20) return first.promise;
    return init?.method === 'PUT' ? new Response(null, { status: 204 }) : Response.json({ items: [], revision: payload(init).viewer ? 'source-r1' : undefined });
  });
  const view = renderHook(() => ({
    viewer: useViewerProgress(3, file, true), lookup: useFileProgress([file]),
  }), { wrapper: auth });
  await act(async () => {});
  expect(view.result.current.viewer.ready).toBe(true);
  act(() => {
    const { save } = view.result.current.viewer;
    save('video', 20, 60);
    save('video', 35, 60);
    save('video', 0, 60);
  });
  const writes = () => calls().filter(([, init]) => init?.method === 'PUT');
  expect(view.result.current.lookup(3, file.path)).toBeUndefined();
  expect(writes().map(([, init]) => payload(init).position)).toEqual([20]);
  view.unmount();
  await act(async () => first.resolve(new Response(null, { status: 204 })));
  expect(writes().map(([, init]) => payload(init).position)).toEqual([20, 0]);
  for (const [, init] of writes()) {
    expect(new Headers(init?.headers).get('X-Cohesion-Account')).toBe('12');
    expect(init?.keepalive).toBe(true);
    expect(payload(init).revision).toBe('source-r1');
  }
});

it('isolates accounts, spaces and sub-millisecond file replacements, and fails open on query errors', async () => {
  const other = { ...file, spaceId: 4 };
  const old = deferred<Response>();
  fetcher.mockImplementation(async (_: RequestInfo | URL, init?: RequestInit) => {
    const user = new Headers(init?.headers).get('X-Cohesion-Account');
    if (user === '12') return old.promise;
    throw new Error('offline');
  });
  const view = renderHook(({ file: current }) => ({
    viewer: useViewerProgress(current.spaceId, current, true), lookup: useFileProgress([current, other]),
  }), { wrapper: auth, initialProps: { file } });
  const changed = { ...file, modTime: '2026-12-04T09:00:00.123456799+09:00' };
  account = 25;
  view.rerender({ file: changed });
  await act(async () => {});
  expect(view.result.current.viewer.ready).toBe(true);
  await act(async () => old.resolve(Response.json({ items: [{ ...file, ...at(18) }, { ...other, ...at(32) }] })));
  expect(view.result.current.viewer.initial).toBeNull();
  expect(view.result.current.lookup(3, file.path)).toBeUndefined();
  expect(view.result.current.lookup(4, file.path)).toBeUndefined();
  fetcher.mockImplementation(async () => Response.json({ items: [{ ...file, ...at(8) }, { ...other, ...at(32) }] }));
  await act(async () => window.dispatchEvent(new Event('focus')));
  expect(view.result.current.lookup(3, file.path)).toBeUndefined();
  expect(view.result.current.lookup(4, file.path)).toEqual(at(32));
});

it('only fetches newly visible rows when scrolling, preserving retained progress', async () => {
  const files = [file, { ...file, path: 'two.mkv' }, { ...file, path: 'three.mkv' }];
  fetcher.mockImplementation(async (_: RequestInfo | URL, init?: RequestInit) =>
    Response.json({ items: payload(init).files.map((f: ProgressFile) => ({ ...f, ...at(10) })) }));
  const view = renderHook(({ start }) => useFileProgress(files.slice(start, start + 2)),
    { wrapper: auth, initialProps: { start: 0 } });
  await act(async () => {});
  view.rerender({ start: 1 });
  expect(view.result.current(3, 'two.mkv')).toEqual(at(10));
  expect(calls().map(([, init]) => payload(init).files.map((f: ProgressFile) => f.path)))
    .toEqual([[file.path, 'two.mkv'], ['three.mkv']]);
  await act(async () => {});
});

it('saves and restores 12 seconds when the first viewer query fails temporarily', async () => {
  let saved: ProgressFile & ReturnType<typeof at> | undefined;
  fetcher.mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockImplementation(async (_: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'PUT') {
        expect(payload(init).revision).toBe('source-r1');
        saved = payload(init);
        return new Response(null, { status: 204 });
      }
      return Response.json({ revision: 'source-r1', items: saved ? [saved] : [] });
    });
  const open = () => renderHook(() => useViewerProgress(3, file, true), { wrapper: auth });
  const first = open();
  await act(async () => {});
  await act(async () => {
    first.result.current.save('video', 12, 60);
    first.unmount();
  });
  const reopened = open();
  await act(async () => {});
  expect(reopened.result.current.initial).toEqual(at(12));
});

it('resumes only the same account and preview revision when the viewer query returns no revision', async () => {
  fetcher.mockImplementation(async () => Response.json({ items: [] }));
  const open = async (revision?: string) => {
    const view = renderHook(() => useViewerProgress(3, file, true, revision), { wrapper: auth });
    await act(async () => {});
    return view;
  };
  const first = await open('original');
  first.result.current.save('video', 12, 60);
  first.unmount();
  expect((await open('replacement')).result.current.initial).toBeNull();
  expect((await open()).result.current.initial).toBeNull();
  account = 13;
  expect((await open('original')).result.current.initial).toBeNull();
  account = 12;
  const resumed = await open('original');
  expect(resumed.result.current.initial).toEqual(at(12));
  resumed.result.current.save('video', 0, 60);
  resumed.unmount();
  expect((await open('original')).result.current.initial).toBeNull();
  expect(calls().some(([, init]) => init?.method === 'PUT')).toBe(false);
});

it('does not retry a denied viewer query or write without a revision', async () => {
  fetcher.mockResolvedValue(new Response(null, { status: 403 }));
  const view = renderHook(() => useViewerProgress(3, file, true), { wrapper: auth });
  await act(async () => {});
  expect(view.result.current.ready).toBe(true);
  await act(async () => view.result.current.save('video', 12, 60));
  expect(fetcher).toHaveBeenCalledTimes(1);
});

it('binds each open to its own revision and never writes when identity is unavailable', async () => {
  let serverRevision: string | undefined;
  fetcher.mockImplementation(async (_: RequestInfo | URL, init?: RequestInit) =>
    init?.method === 'PUT' ? new Response(null, { status: 204 }) : Response.json({ items: [], revision: serverRevision }));
  const open = () => renderHook(() => useViewerProgress(3, file, true), { wrapper: auth });
  const offline = open();
  await act(async () => {});
  expect(offline.result.current.ready).toBe(true);
  act(() => offline.result.current.save('page', 4, 10));
  const putCalls = () => calls().filter(([, init]) => init?.method === 'PUT');
  expect(putCalls()).toHaveLength(0);
  serverRevision = 'first-source';
  const old = open();
  await act(async () => {});
  serverRevision = 'replacement-source';
  const replacement = open();
  await act(async () => {});
  await act(async () => {
    old.result.current.save('page', 3, 10);
    replacement.result.current.save('page', 6, 10);
  });
  expect(putCalls().map(([, init]) => [payload(init).revision, payload(init).position])).toEqual([['replacement-source', 6]]);
});
