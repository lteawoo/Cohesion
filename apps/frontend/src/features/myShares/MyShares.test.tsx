import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useNavigate } from 'react-router';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { apiFetch } from '@/api/client';
import type { ActiveShare, MyShare, ShareHistoryEntry } from './api';
import MyShares from './MyShares';
import { dateTimeInputValue, dayMs, hourMs, readFutureExpiration } from './shareTime';

vi.mock('@/api/client', () => ({ apiFetch: vi.fn() }));
const api = vi.mocked(apiFetch);

function download(expires = Math.floor((Date.now() + 4 * dayMs) / 1000)): ActiveShare {
  return {
    id: 1, kind: 'download', name: 'roadmap.pdf', spaceId: 1, spaceName: 'Design',
    itemCount: 3, byteCount: 1024, token: 'download-test', publicOrigin: 'https://share.example.test', expires,
  };
}

function request(): ActiveShare {
  return {
    id: 1, kind: 'request', name: '원본 접수', spaceId: 2, spaceName: '콘텐츠',
    itemCount: 2, byteCount: 512, byteLimit: 2048, token: 'request-test',
    expires: Math.floor((Date.now() + 2 * hourMs) / 1000),
  };
}

function closed(item: ActiveShare, reason: ShareHistoryEntry['reason'], closedAt = Math.floor(Date.now() / 1000)) {
  const { id, kind, name, spaceId, spaceName, itemCount, byteCount } = item;
  return { id, kind, name, spaceId, spaceName, itemCount, byteCount, reason, closedAt };
}

function Navigation() {
  const navigate = useNavigate();
  return (
    <>
      <button type="button" onClick={() => navigate(-1)}>Back</button>
      <Routes><Route path="/my-shares" element={<MyShares />} /></Routes>
    </>
  );
}

function mount(address = '/my-shares') {
  return render(<MemoryRouter initialEntries={[address]}><Navigation /></MemoryRouter>);
}

function response(items: MyShare[]) {
  return Response.json({ items });
}

function setExpiration(picker: HTMLElement, date: Date) {
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(picker, dateTimeInputValue(date));
    picker.dispatchEvent(new Event('change', { bubbles: true }));
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('ko');
  if (typeof HTMLDialogElement.prototype.showModal !== 'function') {
    Object.defineProperties(HTMLDialogElement.prototype, {
      showModal: { configurable: true, value(this: HTMLDialogElement) { this.open = true; } },
      close: { configurable: true, value(this: HTMLDialogElement) { this.open = false; } },
    });
  }
});

afterEach(() => {
  api.mockReset();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('shows the formatted bundle name in the clipboard fallback dialog', async () => {
  api.mockResolvedValue(response([download()]));
  const user = userEvent.setup();
  const clipboard = vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValueOnce(new Error('Clipboard unavailable'));
  const page = mount();
  const copyName = 'roadmap.pdf 외 2개 링크 복사';

  await user.click(await page.findByRole('button', { name: copyName }));

  expect(await page.findByRole('dialog', { name: copyName })).toBeTruthy();
  clipboard.mockRestore();
});

it('filters linked downloads and file requests by name, space, type and status and restores filters on Back', async () => {
  api.mockImplementation(async (path: RequestInfo | URL) => path === '/api/me/shares?view=history'
    ? response([closed(download(), 'revoked')])
    : response([download(), request()]));
  const user = userEvent.setup();
  const page = mount();
  expect(await page.findByText('roadmap.pdf 외 2개')).toBeTruthy();
  expect(page.getByText('512 B / 2 KB')).toBeTruthy();
  await user.selectOptions(page.getByLabelText('상태'), 'soon');
  expect(page.queryByText('roadmap.pdf 외 2개')).toBeNull();
  const search = page.getByRole('searchbox', { name: '이름 또는 스페이스 검색' });
  await user.type(search, '콘텐츠');
  expect(page.getByText('원본 접수')).toBeTruthy();
  await user.selectOptions(page.getByLabelText('공유 유형'), 'download');
  expect(page.getByText('검색 조건에 맞는 공유가 없습니다.')).toBeTruthy();
  await user.click(page.getByRole('link', { name: '내역' }));
  expect(await page.findByText('검색 조건에 맞는 공유가 없습니다.')).toBeTruthy();
  await user.selectOptions(page.getByLabelText('종료 사유'), 'expired');
  await user.click(page.getByRole('button', { name: 'Back' }));
  expect((page.getByLabelText('상태') as HTMLSelectElement).value).toBe('soon');
  expect((page.getByLabelText('공유 유형') as HTMLSelectElement).value).toBe('download');
  expect((page.getByRole('searchbox') as HTMLInputElement).value).toBe('콘텐츠');
});

it('validates local expiry, keeps the public address, and distinguishes ending a share from deleting history', async () => {
  const user = userEvent.setup();
  const item = download();
  let active = [item, request()];
  let history: ShareHistoryEntry[] = [];
  api.mockImplementation(async (path: RequestInfo | URL, init?: RequestInit) => {
    if (path === '/api/me/shares?view=history') return response(history);
    if (path === '/api/me/shares?view=active') return response(active);
    if (path === '/api/me/shares/download/1' && init?.method === 'PATCH') {
      active = [{ ...item, ...JSON.parse(String(init.body)) }, request()];
    } else if (path === '/api/me/shares/download/1' && init?.method === 'DELETE') {
      active = [request()];
      history = [closed(item, 'revoked')];
    } else if (path === '/api/me/shares/history/download/1' && init?.method === 'DELETE') {
      history = [];
    } else {
      throw new Error('Unexpected request');
    }
    return new Response(null, { status: 204 });
  });
  const clipboard = vi.spyOn(navigator.clipboard, 'writeText');
  const publicAddress = 'https://share.example.test/share#download-test';
  const page = mount();
  const copyName = 'roadmap.pdf 외 2개 링크 복사';
  await user.click(await page.findByRole('button', { name: copyName }));
  expect(clipboard).toHaveBeenLastCalledWith(publicAddress);

  const manage = () => page.getByRole('button', { name: 'roadmap.pdf 외 2개 관리' });
  await user.click(manage());
  await user.click(page.getByRole('button', { name: '만료일 변경' }));
  const picker = page.getByLabelText('새 만료 시각');
  const save = page.getByRole('button', { name: '만료일 저장' });
  setExpiration(picker, new Date(Date.now() - dayMs));
  await user.click(save);
  expect(page.getByRole('alert').textContent).toContain('현재 시각 이후');
  expect(api).not.toHaveBeenCalledWith('/api/me/shares/download/1', expect.objectContaining({ method: 'PATCH' }));

  const future = new Date(Date.now() + hourMs);
  future.setSeconds(0, 0);
  setExpiration(picker, future);
  await user.click(save);
  expect(await page.findByText('만료일을 변경했습니다.')).toBeTruthy();
  expect(api).toHaveBeenCalledWith('/api/me/shares/download/1', expect.objectContaining({
    method: 'PATCH', body: JSON.stringify({ expires: future.getTime() / 1000 }),
  }));
  await user.click(page.getByRole('button', { name: copyName }));
  expect(clipboard).toHaveBeenLastCalledWith(publicAddress);

  await user.click(manage());
  await user.click(page.getByRole('button', { name: '지금 종료' }));
  expect(page.getByRole('dialog', { name: '지금 종료할까요?' })).toBeTruthy();
  expect(page.getByText(/새 다운로드를 시작할 수 없게/)).toBeTruthy();
  await user.click(page.getByRole('button', { name: '지금 종료' }));
  expect(await page.findByText('공유를 종료했습니다.')).toBeTruthy();
  expect(page.queryByRole('button', { name: copyName })).toBeNull();
  expect(api).toHaveBeenCalledWith('/api/me/shares/download/1', { method: 'DELETE' });

  await user.click(page.getByRole('link', { name: '내역' }));
  expect(await page.findByText('수동 종료', { selector: 'span' })).toBeTruthy();
  expect(page.queryByRole('button', { name: /링크 복사/ })).toBeNull();
  await user.click(page.getByRole('button', { name: 'roadmap.pdf 외 2개 내역 삭제' }));
  expect(page.getByRole('dialog', { name: '이 내역을 삭제할까요?' })).toBeTruthy();
  expect(page.getByText(/파일은 그대로/)).toBeTruthy();
  await user.click(page.getByRole('button', { name: '내역 삭제' }));
  expect(await page.findByText('내역을 삭제했습니다.')).toBeTruthy();
  expect(api).toHaveBeenCalledWith('/api/me/shares/history/download/1', { method: 'DELETE' });
}, 15_000);

it('removes a share at expiry while the view stays open and shows history within the retention boundary', async () => {
  const now = Math.floor(Date.now() / 1000) * 1000;
  vi.useFakeTimers();
  vi.setSystemTime(now);
  const item = download(now / 1000 + 1);
  api.mockImplementation(async (path: RequestInfo | URL) => {
    if (path === '/api/me/shares?view=active') return response([item]);
    return response([
      closed(item, 'expired', item.expires),
      closed(request(), 'revoked', Math.floor(Date.now() / 1000) - 90 * dayMs / 1000),
    ]);
  });
  const page = mount();
  await act(async () => {});
  expect(page.getByRole('button', { name: 'roadmap.pdf 외 2개 링크 복사' })).toBeTruthy();
  await act(async () => { page.getByRole('button', { name: 'roadmap.pdf 외 2개 관리' }).click(); });
  expect(page.getByRole('button', { name: '만료일 변경' })).toBeTruthy();
  await act(async () => { await vi.advanceTimersByTimeAsync(1000); });
  expect(page.getByText('사용 중인 공유가 없습니다.')).toBeTruthy();
  expect(page.getByRole('alert').textContent).toContain('이미 종료됐거나');
  expect(page.queryByRole('button', { name: '만료일 변경' })).toBeNull();
  await act(async () => { page.getByRole('button', { name: '닫기' }).click(); });
  await act(async () => { page.getByRole('link', { name: '내역' }).click(); });
  expect(page.getByRole('button', { name: 'roadmap.pdf 외 2개 내역 삭제' })).toBeTruthy();
  expect(page.queryByText('원본 접수')).toBeNull();
});

it('round-trips device time and preserves the exact original timestamp when its local input is unchanged', () => {
  const expiry = Date.UTC(2027, 2, 14, 8, 9, 32) / 1000;
  const value = dateTimeInputValue(new Date(expiry * 1000));
  expect(readFutureExpiration(value, expiry, 0)).toBe(expiry);
  expect(readFutureExpiration(value, expiry, expiry * 1000)).toBeNull();
  expect(readFutureExpiration('', expiry, 0)).toBeNull();
});
