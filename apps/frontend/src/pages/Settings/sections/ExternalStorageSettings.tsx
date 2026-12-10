import type { ChangeEvent } from 'react';
import { Alert, Button, Input, Modal, Space, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import SettingGroup from '../components/SettingGroup';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SMBFields from '@/features/externalStorage/SMBFields';
import { emptySMBConfig, externalStorageAPI, storageErrorKey, type StorageConnection } from '@/features/externalStorage/api';
import '@/features/externalStorage/externalStorage.css';

export default function ExternalStorageSettings() {
  const { t } = useTranslation();
  const [items, setItems] = useState<StorageConnection[]>([]);
  const [error, setError] = useState<string>();
  const [pending, setPending] = useState(false);
  const [adding, setAdding] = useState(false);
  const [config, setConfig] = useState(emptySMBConfig);
  const [editing, setEditing] = useState<StorageConnection>();
  const [password, setPassword] = useState('');
  const [passed, setPassed] = useState(false);
  const refresh = useCallback(async () => {
    try {
      setItems(await externalStorageAPI.connections());
    } catch (failure) {
      setError(storageErrorKey(failure));
    }
  }, []);
  useEffect(() => { void refresh(); }, [refresh]);

  async function run(action: () => Promise<unknown>, onSuccess?: () => void) {
    setPending(true);
    setError(undefined);
    try {
      await action();
      onSuccess?.();
      await refresh();
    } catch (failure) {
      setError(storageErrorKey(failure));
    } finally {
      setPending(false);
    }
  }

  function add() {
    setPassed(false);
    setError(undefined);
    setConfig(emptySMBConfig);
    setAdding(true);
  }

  const alert = error && <Alert showIcon type="error" message={t(error)} />;
  return <div className="settings-section">
    <SettingSectionHeader title={t('externalStorage.title')} />
    <SettingGroup title={t('externalStorage.connections')} action={
      <Button type="primary" onClick={add}>{t('externalStorage.newConnection')}</Button>
    }>
      {!adding && !editing && alert}
      {items.length === 0 && <Typography.Text type="secondary">{t('externalStorage.empty')}</Typography.Text>}
      {items.map(item => <div key={item.id} className="storage-form" style={{ padding: '8px 0' }}>
        <Typography.Text strong>{item.name}</Typography.Text>
        <Typography.Text>{[
          item.host + '/' + item.share,
          t(item.paused ? 'externalStorage.paused' : 'externalStorage.active'),
          item.lastSuccess ? new Date(item.lastSuccess * 1000).toLocaleString() : '',
        ].filter(Boolean).join(' · ')}</Typography.Text>
        <Typography.Text type="secondary">{t('externalStorage.usedBy', { names: item.spaces.join(', ') || '—' })}</Typography.Text>
        <Space wrap>
          <Button disabled={pending || item.paused} onClick={() => void run(() => externalStorageAPI.folders(item.id, ''))}>
            {t('externalStorage.connectionTest')}
          </Button>
          <Button disabled={pending} onClick={() => { setPassword(''); setError(undefined); setEditing(item); }}>
            {t('externalStorage.changePassword')}
          </Button>
          <Button disabled={pending} onClick={() => void run(() => externalStorageAPI.pause(item.id, !item.paused))}>
            {t(item.paused ? 'externalStorage.resume' : 'externalStorage.pause')}
          </Button>
        </Space>
      </div>)}
    </SettingGroup>
    <Modal open={adding} title={t('externalStorage.smbConnection')} onCancel={() => setAdding(false)}
      onOk={() => void run(() => externalStorageAPI.addSMB(config), () => setAdding(false))}
      okText={t('externalStorage.save')} cancelText={t('mainSider.cancel')} confirmLoading={pending}
      okButtonProps={{ disabled: !passed }}>
      <div className="storage-form">
        <SMBFields value={config} onChange={value => { setConfig(value); setPassed(false); setError(undefined); }} disabled={pending} />
        <Button disabled={!config.name || !config.host || !config.share || !config.username || !config.password}
          loading={pending} onClick={() => void run(() => externalStorageAPI.testSMB(config, ''), () => setPassed(true))}>
          {t('externalStorage.connectionTest')}
        </Button>
        {alert}
      </div>
    </Modal>
    {editing && <Modal open title={t('externalStorage.changePassword')} onCancel={() => setEditing(undefined)}
      onOk={() => void run(() => externalStorageAPI.changePassword(editing.id, password), () => setEditing(undefined))}
      okText={t('externalStorage.save')} cancelText={t('mainSider.cancel')} confirmLoading={pending}
      okButtonProps={{ disabled: !password }}>
      <label>{t('externalStorage.password')}
        <Input.Password value={password} autoComplete="new-password" onChange={(event: ChangeEvent<HTMLInputElement>) => setPassword(event.target.value)} />
      </label>
      {alert}
    </Modal>}
  </div>;
}
