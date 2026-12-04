import { apiFetch } from './client';

export async function recordFileOpen(spaceId: number, path: string) {
  const response = await apiFetch('/api/library/recent/opened', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ spaceId, path }),
  });
  if (response.ok) window.dispatchEvent(new Event('cohesion:recent-opened'));
}
