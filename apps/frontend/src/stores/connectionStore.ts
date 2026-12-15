import { create } from 'zustand';

export type Connection = 'changed' | 'offline' | 'checking' | 'paused';
type Result = 'restored' | 'offline' | 'changed' | 'paused';
interface ConnectionState {
  adminAlerts: number;
  states: Partial<Record<number, Connection>>;
  pending: Map<number, (result: Result) => void>;
}

export const useConnectionStore = create<ConnectionState>(() => ({ adminAlerts: 0, states: {}, pending: new Map() }));

export function trackCheck(id: number, complete: (result: Result) => void) {
  useConnectionStore.setState(({ states, pending }) => ({
    states: { ...states, [id]: 'checking' },
    pending: new Map(pending).set(id, complete),
  }));
}

// A poll started before a confirmation must not settle that request.
export function publishConnections(spaces: { spaceId: number; connection?: Connection; offline: boolean }[],
  startedWith: ConnectionState['pending'], adminAlerts = 0) {
  const { pending } = useConnectionStore.getState();
  if (startedWith !== pending) return;
  const states: ConnectionState['states'] = {};
  const remaining = new Map<number, (result: Result) => void>();
  for (const { spaceId, connection, offline } of spaces) {
    const state = offline ? connection ?? 'offline' : undefined;
    if (state) states[spaceId] = state;
    const finish = pending.get(spaceId);
    if (!finish) continue;
    if (state === 'checking') remaining.set(spaceId, finish);
    else finish(state ?? 'restored');
  }
  useConnectionStore.setState({ adminAlerts, states, pending: remaining });
}

export function clearConnections() {
  useConnectionStore.setState({ adminAlerts: 0, states: {}, pending: new Map() });
}
