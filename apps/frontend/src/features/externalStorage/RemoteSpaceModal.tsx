import type { ChangeEvent } from 'react';
import { Alert, Button, Input, Modal, Select } from 'antd';
import { FolderOutlined } from '@ant-design/icons';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  emptySMBConfig, externalStorageAPI, storageErrorKey,
  type StorageConnection, type StorageFolder, type StorageKind,
} from './api';
import { useGoogleAuthorization } from './useGoogleAuthorization';
import { storagePathName } from './drivePath';
import SMBFields from './SMBFields';
import './externalStorage.css';

interface Props {
  kind: StorageKind;
  onClose: () => void;
  onCreated: (id: number) => Promise<void>;
}

export default function RemoteSpaceModal({ kind, onClose, onCreated }: Props) {
  const { t } = useTranslation();
  const [connections, setConnections] = useState<StorageConnection[]>([]);
  const google = kind === 'google_drive';
  const { authorize, authorizing, cancel: cancelAuthorization } = useGoogleAuthorization();
  const [googleState, setGoogleState] = useState('');
  const [connectionId, setConnectionId] = useState(0);
  const [config, setConfig] = useState(emptySMBConfig);
  const [directory, setDirectory] = useState<{ path: string; entries: StorageFolder[] }>();
  const [name, setName] = useState('');
  const [nameEdited, setNameEdited] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  useEffect(() => {
    let active = true;
    externalStorageAPI.connections().then(items => {
      if (active) setConnections(items.filter(item => item.kind === kind));
    }, failure => {
      if (active) setError(storageErrorKey(failure, kind));
    });
    return () => { active = false; };
  }, [kind]);

  async function browse(path: string) {
    setPending(true);
    setError(undefined);
    try {
      let state = googleState;
      if (google && !connectionId && !state) {
        state = await authorize({ name: config.name.trim() });
        setGoogleState(state);
      }
      let entries: StorageFolder[];
      if (connectionId) entries = await externalStorageAPI.folders(connectionId, path);
      else if (google) entries = await externalStorageAPI.googleFolders(state, path);
      else entries = await externalStorageAPI.testSMB(config, path);
      setDirectory({ path, entries: entries.filter(entry => entry.isDir) });
      if (!nameEdited) setName(storagePathName(path.split('/').at(-1) || '', kind) || config.share || config.name || connections.find(item => item.id === connectionId)?.name || '');
    } catch (failure) {
      setError(storageErrorKey(failure, kind));
    } finally {
      setPending(false);
    }
  }

  async function create() {
    if (!directory || !name.trim()) return;
    setPending(true);
    setError(undefined);
    try {
      const result = await externalStorageAPI.addSpace({
        name: name.trim(), root: directory.path, kind,
        ...(connectionId ? { connectionId } : google ? { googleState } : { config }),
      });
      await onCreated(result.id);
      onClose();
    } catch (failure) {
      setError(storageErrorKey(failure, kind));
    } finally {
      setPending(false);
    }
  }

  const canTest = Boolean(connectionId || (google ? config.name.trim() : (config.name.trim() && config.host.trim() && config.share.trim() && config.username.trim() && config.password)));
  const parent = directory?.path.split('/').slice(0, -1).join('/') || '';
  const canClose = !pending || authorizing;
  return <Modal open centered title={t(google ? 'externalStorage.googleConnection' : 'externalStorage.smbConnection')}
    onCancel={() => { if (authorizing) cancelAuthorization(); else onClose(); }} onOk={() => void create()}
    cancelText={t('mainSider.cancel')} okText={t('mainSider.addSpace')} confirmLoading={pending && !authorizing}
    okButtonProps={{ disabled: !directory || !name.trim() || pending }}
    cancelButtonProps={{ disabled: !canClose }} closable={canClose} keyboard={canClose} maskClosable={canClose}>
    <div className="storage-form">
      {connections.length > 0 && <label>
        {t('externalStorage.connection')}
        <Select aria-label={t('externalStorage.connection')} disabled={pending} value={connectionId}
          onChange={(value: number) => { setConnectionId(value); setDirectory(undefined); setError(undefined); }}
          options={[
            { value: 0, label: t('externalStorage.newConnection') },
            ...connections.map(item => ({ value: item.id, label: item.name, disabled: item.paused })),
          ]} />
      </label>}
      {google && !connectionId && <>
        <label>{t('externalStorage.name')}<Input disabled={pending || Boolean(googleState)} value={config.name}
          onChange={(event: ChangeEvent<HTMLInputElement>) => setConfig({ ...config, name: event.target.value })} /></label>
        {!googleState && <Alert type="info" message={t('externalStorage.driveScope')} />}
      </>}
      {!google && !connectionId && <SMBFields value={config} disabled={pending} onChange={value => {
        setConfig(value);
        setDirectory(undefined);
        setError(undefined);
      }} />}
      {!directory && <Button onClick={() => void browse('')} loading={pending} disabled={!canTest}>
        {t(connectionId ? 'externalStorage.folderSelection' : google ? 'externalStorage.googleAuthorize' : 'externalStorage.connectionTest')}
      </Button>}
      {directory && <>
        <label>{t('externalStorage.folderSelection')}</label>
        <div className="storage-folders">
          {directory.path && <Button type="text" disabled={pending} onClick={() => void browse(parent)}>..</Button>}
          {directory.entries.map(folder => <Button key={folder.path} type="text" icon={<FolderOutlined aria-hidden />}
            disabled={pending} onClick={() => void browse(folder.path)}>{folder.name}</Button>)}
        </div>
        <div>{t('externalStorage.currentFolder', { path: directory.path.split('/').map(part => storagePathName(part, kind)).join('/') || '/' })}</div>
        <label>{t('externalStorage.spaceName')}<Input disabled={pending} value={name}
          onChange={(event: ChangeEvent<HTMLInputElement>) => { setNameEdited(true); setName(event.target.value); }} /></label>
        <div>{t('externalStorage.readOnly')}</div>
      </>}
      {error && <Alert type={error === 'externalStorage.googleAuthorizationCanceled' ? 'info' : 'error'}
        showIcon message={t(error)} />}
    </div>
  </Modal>;
}
