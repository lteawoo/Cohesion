import type { ChangeEvent } from 'react';
import { Alert, Button, Dropdown, Input, Modal, Space, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import SettingGroup from '../components/SettingGroup';
import SettingSectionHeader from '../components/SettingSectionHeader';
import GoogleDriveSetupGate from '@/features/externalStorage/GoogleDriveSetupGate';
import SMBFields from '@/features/externalStorage/SMBFields';
import { emptySMBConfig, externalStorageAPI, storageErrorKey, type GoogleDriveSetup, type StorageConnection, type StorageKind } from '@/features/externalStorage/api';
import { useGoogleAuthorization } from '@/features/externalStorage/useGoogleAuthorization';
import '@/features/externalStorage/externalStorage.css';

export default function ExternalStorageSettings() {
  const { t } = useTranslation();
  const [items, setItems] = useState<StorageConnection[]>([]);
  const [error, setError] = useState<string>();
  const [pending, setPending] = useState(false);
  const [adding, setAdding] = useState<StorageKind>();
  const [driveSetup, setDriveSetup] = useState<GoogleDriveSetup>();
  const driveEnabled = driveSetup?.status === 'saved' || driveSetup?.status === 'server_managed';
  const { authorize: authorizeGoogle, authorizing, cancel: cancelAuthorization } = useGoogleAuthorization();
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
  useEffect(() => {
    void refresh();
    let active = true;
    externalStorageAPI.googleSetup().then(value => {
      if (active) setDriveSetup(value);
    }, () => {});
    return () => { active = false; };
  }, [refresh]);

  async function run(action: () => Promise<unknown>, onSuccess?: () => void) {
    setPending(true);
    setError(undefined);
    try {
      await action();
      onSuccess?.();
      await refresh();
    } catch (failure) {
      const message = storageErrorKey(failure);
      if (message === 'externalStorage.googleAuthorizationCompleted') await refresh();
      setError(message);
    } finally {
      setPending(false);
    }
  }

  function add(kind: StorageKind) {
    setPassed(false);
    setError(undefined);
    setConfig(emptySMBConfig);
    setAdding(kind);
  }

  const info = error === 'externalStorage.googleAuthorizationCanceled' || error === 'externalStorage.googleAuthorizationCompleted';
  const alert = error && <Alert showIcon type={info ? 'info' : 'error'} message={t(error)} />;
  return <div className="settings-section">
    <SettingSectionHeader title={t('externalStorage.title')} />
    <SettingGroup title={t('externalStorage.connections')} action={
      <Dropdown disabled={pending} trigger={['click']} menu={{ items: [{ key: 'smb', label: 'SMB' }, { key: 'google_drive', label: 'Google Drive' }],
        onClick: ({ key }: { key: string }) => add(key === 'google_drive' ? 'google_drive' : 'smb') }}>
        <Button type="primary">{t('externalStorage.newConnection')}</Button>
      </Dropdown>
    }>
      {driveSetup && <Typography.Text type="secondary">
        {t(`externalStorage.googleSetupStatus.${driveSetup.status}`)}
      </Typography.Text>}
      {!adding && !editing && alert}
      {!adding && authorizing && <Button onClick={cancelAuthorization}>{t('mainSider.cancel')}</Button>}
      {items.length === 0 && <Typography.Text type="secondary">{t('externalStorage.empty')}</Typography.Text>}
      {items.map(item => <div key={item.id} className="storage-form" style={{ padding: '8px 0' }}>
        <Typography.Text strong>{item.name}</Typography.Text>
        <Typography.Text>{[
          item.kind === 'google_drive' ? 'Google Drive · ' + item.username : item.host + '/' + item.share,
          t(item.paused ? 'externalStorage.paused' : 'externalStorage.active'),
          item.lastSuccess ? new Date(item.lastSuccess * 1000).toLocaleString() : '',
        ].filter(Boolean).join(' · ')}</Typography.Text>
        <Typography.Text type="secondary">{t('externalStorage.usedBy', { names: item.spaces.join(', ') || '—' })}</Typography.Text>
        <Space wrap>
          <Button disabled={pending || item.paused} onClick={() => void run(() => externalStorageAPI.folders(item.id, ''))}>
            {t('externalStorage.connectionTest')}
          </Button>
          {item.kind === 'google_drive' ? <Button disabled={pending || !driveEnabled} onClick={() => void run(
            () => authorizeGoogle({ connectionId: item.id }),
          )}>{t('externalStorage.googleReconnect')}</Button> : (
            <Button disabled={pending} onClick={() => { setPassword(''); setError(undefined); setEditing(item); }}>
              {t('externalStorage.changePassword')}
            </Button>
          )}
          <Button disabled={pending} onClick={() => void run(() => externalStorageAPI.pause(item.id, !item.paused))}>
            {t(item.paused ? 'externalStorage.resume' : 'externalStorage.pause')}
          </Button>
        </Space>
      </div>)}
    </SettingGroup>
    <Modal open={adding === 'smb'} title={t('externalStorage.smbConnection')} onCancel={() => setAdding(undefined)}
      onOk={() => void run(() => externalStorageAPI.addSMB(config), () => setAdding(undefined))}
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
    {adding === 'google_drive' && <GoogleDriveSetupGate onClose={() => setAdding(undefined)} onConfigured={setDriveSetup}>
      <Modal open centered title={t('externalStorage.googleConnection')}
        onCancel={() => { if (authorizing) cancelAuthorization(); else setAdding(undefined); }}
        onOk={() => void run(async () => externalStorageAPI.addGoogle(await authorizeGoogle({ name: config.name.trim() })),
          () => setAdding(undefined))}
        okText={t('externalStorage.googleAuthorize')} cancelText={t('mainSider.cancel')} confirmLoading={pending && !authorizing}
        okButtonProps={{ disabled: pending || !config.name.trim() }} cancelButtonProps={{ disabled: pending && !authorizing }}
        closable={!pending || authorizing} keyboard={!pending || authorizing} maskClosable={!pending || authorizing}>
        <div className="storage-form">
          <label>{t('externalStorage.name')}<Input disabled={pending} value={config.name}
            onChange={(event: ChangeEvent<HTMLInputElement>) => setConfig({ ...config, name: event.target.value })} /></label>
          <Alert type="info" message={t('externalStorage.driveScope')} />
          {alert}
        </div>
      </Modal>
    </GoogleDriveSetupGate>}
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
