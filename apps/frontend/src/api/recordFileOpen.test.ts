import { expect, it, vi } from 'vitest';
import { apiFetch } from './client';
import { recordFileOpen } from './recordFileOpen';

vi.mock('./client', () => ({ apiFetch: vi.fn() }));

it('refreshes the private list only after the server accepts a viewer open', async () => {
  const refresh = vi.fn();
  window.addEventListener('cohesion:recent-opened', refresh);
  try {
    vi.mocked(apiFetch)
      .mockResolvedValueOnce(new Response(null, { status: 403 }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    await recordFileOpen(3, '프로젝트/요약.txt');
    expect(refresh).not.toHaveBeenCalled();
    await recordFileOpen(3, '프로젝트/요약.txt');
    expect(refresh).toHaveBeenCalledOnce();
    expect(apiFetch).toHaveBeenLastCalledWith('/api/library/recent/opened', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ spaceId: 3, path: '프로젝트/요약.txt' }),
    });
  } finally {
    window.removeEventListener('cohesion:recent-opened', refresh);
  }
});
