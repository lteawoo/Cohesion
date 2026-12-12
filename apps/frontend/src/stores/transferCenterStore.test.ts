import { beforeEach, describe, expect, it } from 'vitest';
import { useTransferCenterStore } from './transferCenterStore';

describe('transferCenterStore', () => {
  beforeEach(() => {
    window.sessionStorage.clear();
    useTransferCenterStore.persist.clearStorage();
    useTransferCenterStore.getState().reset();
    useTransferCenterStore.setState({ ownerId: null });
  });

  it('keeps two independent histories and protects unfinished work across reloads', async () => {
    useTransferCenterStore.setState({ ownerId: 17 });
    const { upsertTransfer } = useTransferCenterStore.getState();
    upsertTransfer({ kind: 'download', id: 'active', name: 'file', status: 'running', updatedAt: 1 });
    upsertTransfer({ kind: 'archive', id: 'ready', jobId: 'job', spaceId: 1, name: 'zip', status: 'ready', updatedAt: 1 });
    upsertTransfer({ kind: 'upload', id: 'resume', name: 'a', status: 'failed', spaceId: 1,
      loaded: 1, total: 2, progressPercent: 50, updatedAt: 1, resume: { sessionId: 'active', targetPath: '', lastModified: 0 } });
    const statuses = ['failed', 'expired', 'canceled'] as const;
    for (let i = 0; i < 1000; i++) {
      const status = statuses[i % 3];
      upsertTransfer({ kind: 'download', id: 'd' + i, name: 'file', status, updatedAt: i + 2 });
      upsertTransfer({ kind: 'archive', id: 'z' + i, spaceId: 1, requestedPaths: ['a'], name: 'zip', status, updatedAt: i + 2 });
    }
    const expected = ['active', 'ready', 'resume'];
    for (let i = 976; i < 1000; i++) expected.push('d' + i, 'z' + i);
    const ids = () => useTransferCenterStore.getState().transfers.map(item => item.id).sort();
    expect(ids().length).toBe(51);
    expect(ids()).toEqual(expected.sort());
    await useTransferCenterStore.persist.rehydrate();
    expect(ids()).toEqual(expected);
  });

  it('trims legacy owner history on restore even before the next transfer', async () => {
    const transfers = Array.from({ length: 500 }, (_, i) => ({
      id: String(i), kind: 'upload', name: 'file', status: 'failed', spaceId: 1, updatedAt: i,
      loaded: 0, total: 1, progressPercent: 0, resume: { sessionId: '', targetPath: '', lastModified: 1 },
    }));
    window.sessionStorage.setItem('cohesion-transfer-center-v1', JSON.stringify({ state: { ownerId: 1, transfers }, version: 0 }));
    await useTransferCenterStore.persist.rehydrate();
    expect(useTransferCenterStore.getState().transfers).toHaveLength(24);
    expect(useTransferCenterStore.getState().transfers.at(-1)?.id).toBe('476');
    const saved = JSON.parse(window.sessionStorage.getItem('cohesion-transfer-center-v1') ?? '{}');
    expect(saved.state.transfers).toHaveLength(24);
  });

  it('keeps active transfers ahead of terminal history', () => {
    useTransferCenterStore.getState().upsertTransfer({
      id: 'terminal',
      kind: 'download',
      name: 'done.pdf',
      status: 'handed_off',
      updatedAt: 10,
    });
    useTransferCenterStore.getState().upsertTransfer({
      id: 'active',
      kind: 'upload',
      name: 'active.bin',
      status: 'uploading',
      loaded: 8,
      total: 16,
      progressPercent: 50,
      updatedAt: 5,
    });

    expect(useTransferCenterStore.getState().transfers.map((transfer) => transfer.id)).toEqual([
      'active',
      'terminal',
    ]);
  });

  it('evicts the oldest clearable terminal entries beyond the session cap', () => {
    Array.from({ length: 25 }).forEach((_, index) => {
      useTransferCenterStore.getState().upsertTransfer({
        id: `download-${index + 1}`,
        kind: 'download',
        name: `download-${index + 1}.zip`,
        status: 'handed_off',
        updatedAt: index + 1,
      });
    });

    const transfers = useTransferCenterStore.getState().transfers;
    expect(transfers).toHaveLength(24);
    expect(transfers.some((transfer) => transfer.id === 'download-1')).toBe(false);
    expect(transfers[0]?.id).toBe('download-25');
  });

  it('discards malformed persisted transfer records', async () => {
    const storageKey = 'cohesion-transfer-center-v1';
    for (const transfers of [undefined, {}, [null, {}, { name: 'malformed' }]]) {
      window.sessionStorage.setItem(storageKey, JSON.stringify({ state: { ownerId: 1, transfers }, version: 0 }));
      await useTransferCenterStore.persist.rehydrate();
      expect(useTransferCenterStore.getState().transfers).toEqual([]);
    }
  });

  it('persists serializable transfer metadata in session storage', () => {
    useTransferCenterStore.getState().upsertTransfer({
      id: 'archive-1',
      kind: 'archive',
      name: 'docs.zip',
      status: 'running',
      jobId: 'job-1',
      spaceId: 1,
      processedItems: 1,
      totalItems: 4,
      processedSourceBytes: 64,
      totalSourceBytes: 256,
      updatedAt: 10,
    });

    const raw = window.sessionStorage.getItem('cohesion-transfer-center-v1');
    expect(raw).toBeTruthy();
    const persisted = JSON.parse(raw ?? '{}');
    expect(persisted.state.transfers[0]).toMatchObject({
      id: 'archive-1',
      kind: 'archive',
      jobId: 'job-1',
      spaceId: 1,
      status: 'running',
    });
  });
});
