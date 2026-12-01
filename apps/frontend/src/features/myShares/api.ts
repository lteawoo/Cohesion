import { apiFetch } from '@/api/client';
import { toApiError } from '@/api/error';

export type ShareView = 'active' | 'history';
export type ShareKind = 'download' | 'request';
export type ShareEndReason = 'revoked' | 'expired';

interface ShareSummary {
  id: number;
  kind: ShareKind;
  name: string;
  spaceId: number;
  spaceName: string;
  path?: string;
  itemCount: number;
  byteCount: number;
}

export interface ActiveShare extends ShareSummary {
  expires: number;
  token: string;
  publicOrigin?: string;
  byteLimit?: number;
}

export interface ShareHistoryEntry extends ShareSummary {
  closedAt: number;
  reason: ShareEndReason;
}

export type MyShare = ActiveShare | ShareHistoryEntry;
export type ShareChange = { type: 'edit'; expires: number } | { type: 'end' } | { type: 'remove' };

export async function listMyShares(view: ShareView, signal: AbortSignal): Promise<MyShare[]> {
  const response = await apiFetch(`/api/me/shares?view=${view}`, { signal });
  if (!response.ok) throw await toApiError(response, 'Could not load shares');
  const { items }: { items: MyShare[] } = await response.json();
  return items;
}

export async function changeMyShare({ kind, id }: MyShare, change: ShareChange) {
  const collection = change.type === 'remove' ? '/api/me/shares/history' : '/api/me/shares';
  const response = await apiFetch(`${collection}/${kind}/${id}`, change.type === 'edit' ? {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ expires: change.expires }),
  } : { method: 'DELETE' });
  if (!response.ok) throw await toApiError(response, 'Could not update share');
}
