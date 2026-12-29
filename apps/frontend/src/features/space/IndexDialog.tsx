import '@/assets/css/settings.css';
import { useEffect, useRef, useState } from 'react';
import { Alert, App, Button, Collapse, Modal, Select, Space, Spin, Switch, Tabs, Typography } from 'antd';
import { useDiscardChanges } from '@/components/useDiscardChanges';
import { useTranslation } from 'react-i18next';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import SettingRow from '@/pages/Settings/components/SettingRow';

interface Policy {
  version: number;
  enabled: boolean;
  thumbnails: boolean;
  paused: boolean;
  priority: number;
  folders: string[];
  extensions: string[];
}
type ChangeKind = 'added' | 'modified' | 'removed' | 'excluded';
type Scan = Record<ChangeKind, number> & {
  finished: number;
  full: boolean;
  scope: string;
  discovered: number;
  changes: { path: string; kind: ChangeKind }[];
};
interface IndexDetail {
  policy: Policy;
  files: number;
  folders: number;
  ready: number;
  checked: number;
  checking: boolean;
  history: Scan[];
}
export interface IndexTarget {
  id: number;
  name: string;
  folder?: string;
  settings?: boolean;
}
interface Props {
  target: IndexTarget;
  onClose: () => void;
  onSaved?: () => void;
}

function History({ data }: { data: IndexDetail }) {
  const { t, i18n } = useTranslation();
  const date = (stamp: number) => new Date(stamp).toLocaleString(i18n.language);
  const kinds: ChangeKind[] = ['added', 'modified', 'removed', 'excluded'];
  return <>
    <SettingRow left={t('indexing.checked')} right={data.checked ? date(data.checked) : '—'} />
    <SettingRow left={t('indexing.indexed')} right={t('indexing.totals', { files: data.files, folders: data.folders })} />
    <SettingRow left={t('indexing.ready')} right={data.ready.toLocaleString(i18n.language)} />
    <Typography.Paragraph type="secondary">{t('indexing.retention')}</Typography.Paragraph>
    {!data.history.length ? t('indexing.empty') : <Collapse size="small" accordion items={data.history.map((scan, index) => {
      const total = kinds.reduce((sum, kind) => sum + scan[kind], 0);
      return {
        key: String(index),
        label: <div style={{ overflowWrap: 'anywhere' }}>
          <bdi>{scan.full ? t('indexing.full') : scan.scope || t('indexing.partial')}</bdi>
          <div><Typography.Text type="secondary">{date(scan.finished)} · {t('indexing.checkedCount', { count: scan.discovered })}</Typography.Text></div>
          <Space wrap>{kinds.map(kind => <span key={kind}>{t(`indexing.${kind}`)} {scan[kind]}</span>)}</Space>
        </div>,
        children: <div style={{ maxHeight: 240, overflow: 'auto' }}>
          {scan.changes.map(change => <div key={change.path} className="index-change">
            <Typography.Text type="secondary">{t(`indexing.${change.kind}`)}</Typography.Text>
            <bdi>{change.path}</bdi>
          </div>)}
          {total > scan.changes.length && t('indexing.truncated', { count: total - scan.changes.length })}
        </div>,
      };
    })} />}
  </>;
}

export function IndexDialog({ target, onClose, onSaved }: Props) {
  const { t } = useTranslation();
  const { message } = App.useApp();
  const { user } = useAuth();
  const writable = user?.role === 'admin' && user.permissions?.includes('server.config.write');
  const [data, setData] = useState<IndexDetail>();
  const [draft, setDraft] = useState<Policy>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const closeButton = useRef<HTMLButtonElement>(null);
  const [tab, setTab] = useState(target.settings || target.folder ? 'rules' : 'history');
  const url = '/api/library/index?id=' + target.id;
  useEffect(() => {
    // The reload action disappears with the error banner.
    if (revision > 0) closeButton.current?.focus();
    const controller = new AbortController();
    let timer: number;
    const read = async (initial: boolean) => {
      try {
        const response = await apiFetch(url, { signal: controller.signal, cache: 'no-store' });
        if (!response.ok) throw new Error();
        const result: IndexDetail = await response.json();
        if (controller.signal.aborted) return;
        setData(result);
        if (initial) {
          const p = result.policy;
          const folder = target.folder;
          setDraft(folder && !p.folders.includes(folder) ? { ...p, folders: [...p.folders, folder] } : p);
        }
        if (result.checking) timer = window.setTimeout(() => void read(false), 2000);
      } catch {
        if (!controller.signal.aborted) setError('processing.loadError');
      }
    };
    void read(true);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [url, target.folder, revision]);

  function reload() {
    setError('');
    setData(undefined);
    setDraft(undefined);
    setRevision(v => v + 1);
  }
  async function submit(save: boolean) {
    if (!writable || !draft || busy) return;
    setBusy(true);
    try {
      const response = await apiFetch(url, save ? {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(draft),
      } : { method: 'POST' });
      if (!response.ok) {
        setError(response.status === 409 ? 'indexing.stale' : response.status === 400 ? 'indexing.invalid' : 'indexing.error');
        return;
      }
      void message.success(t(save ? 'indexing.saved' : 'indexing.requested'));
      onSaved?.();
      if (save) onClose();
      else reload();
    } catch {
      setError('indexing.error');
    } finally {
      setBusy(false);
    }
  }
  const toggle = (key: 'enabled' | 'paused' | 'thumbnails') => draft && <SettingRow left={t(`indexing.${key}`)}
    right={<Switch aria-label={t(`indexing.${key}`)} disabled={!writable || busy || (key === 'thumbnails' && !draft.enabled)}
      checked={key === 'thumbnails' ? draft.enabled && draft.thumbnails : draft[key]}
      onChange={(value: boolean) => setDraft({ ...draft, [key]: value })} />} />;
  const tags = (key: 'folders' | 'extensions') => draft && <div style={{ marginTop: 16 }}>
    <div style={{ marginBottom: 8 }}>{t(`indexing.${key}`)}</div>
    <Select mode="tags" aria-label={t(`indexing.${key}`)} open={false} suffixIcon={null} style={{ width: '100%' }} maxCount={100}
      disabled={!writable || busy} value={draft[key]} placeholder={t(key === 'folders' ? 'indexing.folderHint' : 'indexing.extHint')}
      onChange={(values: string[]) => setDraft({ ...draft, [key]: [...new Set(values.map(value =>
        key === 'folders' ? value.trim() : (value.startsWith('.') ? value : '.' + value).toLowerCase()))] })} />
  </div>;
  const dirty = JSON.stringify(draft) !== JSON.stringify(data?.policy);
  const confirmDiscard = useDiscardChanges(dirty);
  const requestClose = () => { if (!busy) confirmDiscard(onClose); };
  return <Modal open centered className="index-settings-dialog" title={<>{t('indexing.title')} · <bdi>{target.name}</bdi></>} onCancel={requestClose}
    styles={{ body: { maxHeight: 'calc(100dvh - 184px)', overflowY: 'auto' } }} footer={<Space wrap>
      {tab === 'history' && writable && data && <Button loading={data.checking || busy}
        disabled={data.policy.paused || !data.policy.enabled || dirty} onClick={() => submit(false)}>{t('indexing.rescan')}</Button>}
      {dirty && <Typography.Text role="status" type="warning">{t('drafts.pending')}</Typography.Text>}
      <Button ref={closeButton} disabled={busy} onClick={requestClose}>{t('indexing.close')}</Button>
      {writable && draft && (tab === 'rules' || dirty) && <Button type="primary" loading={busy} disabled={!dirty}
        onClick={() => submit(true)}>{t('indexing.save')}</Button>}
    </Space>}>
    {error && <Alert type="error" title={t(error)} action={<Button size="small" disabled={busy} onClick={() => confirmDiscard(reload)}>{t('processing.reload')}</Button>} />}
    {!data && !error && <Spin />}
    {data?.policy.paused && <Alert type="info" title={t('indexing.pausedStatus')} />}
    {data && draft && <Tabs activeKey={tab} onChange={setTab} items={[
      { key: 'history', label: t('indexing.history'), children: <>
        {writable && !data.policy.paused && data.policy.enabled && <Typography.Paragraph type="secondary">{t('indexing.historyHint')}</Typography.Paragraph>}
        <History data={data} />
      </> },
      { key: 'rules', label: t('indexing.settings'), children: <>
        {writable && <Typography.Paragraph type="secondary">{t('indexing.settingsHint')}</Typography.Paragraph>}
        {toggle('paused')}
        {draft.paused && <Typography.Text type="secondary">{t('indexing.pauseHint')}</Typography.Text>}
        {toggle('enabled')}
        {toggle('thumbnails')}
        <SettingRow left={t('indexing.priority')} right={<Select aria-label={t('indexing.priority')} disabled={!writable || busy}
          value={draft.priority} onChange={(priority: number) => setDraft({ ...draft, priority })} options={[
            { value: 1, label: t('indexing.high') }, { value: 0, label: t('indexing.normal') }, { value: -1, label: t('indexing.low') },
          ]} />} />
        {tags('folders')}
        {tags('extensions')}
        <Typography.Paragraph style={{ marginTop: 8, marginBottom: 0 }} type="secondary">{t('indexing.hint')}</Typography.Paragraph>
        {(!draft.enabled || !draft.thumbnails) && <Alert type="warning" title={t(!draft.enabled ? 'indexing.disabledHint' : 'indexing.noThumbs')} />}
      </> },
    ]} />}
  </Modal>;
}
