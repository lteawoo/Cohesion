import type { ChangeEvent } from 'react';
import { Alert, Button, Input, Modal, Select } from 'antd';
import { FolderOutlined } from '@ant-design/icons';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  emptySMBConfig, externalStorageAPI, storageErrorKey,
  type StorageConnection, type StorageFolder,
} from './api';
import SMBFields from './SMBFields';
import './externalStorage.css';

interface Props {
  onClose: () => void;
  onCreated: (id: number) => Promise<void>;
}

export default function RemoteSpaceModal({ onClose, onCreated }: Props) {
  const { t } = useTranslation();
  const [connections, setConnections] = useState<StorageConnection[]>([]);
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
      if (active) setConnections(items);
    }, failure => {
      if (active) setError(storageErrorKey(failure));
    });
    return () => { active = false; };
  }, []);

  async function browse(path: string) {
    setPending(true);
    setError(undefined);
    try {
      const entries = await (connectionId ? externalStorageAPI.folders(connectionId, path) : externalStorageAPI.testSMB(config, path));
      setDirectory({ path, entries: entries.filter(entry => entry.isDir) });
      if (!nameEdited) setName(path.split('/').at(-1) || config.share || connections.find(item => item.id === connectionId)?.name || '');
    } catch (failure) {
      setError(storageErrorKey(failure));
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
        name: name.trim(), root: directory.path,
        ...(connectionId ? { connectionId } : { config }),
      });
      await onCreated(result.id);
      onClose();
    } catch (failure) {
      setError(storageErrorKey(failure));
    } finally {
      setPending(false);
    }
  }

  const canTest = Boolean(connectionId || (config.name.trim() && config.host.trim() && config.share.trim() && config.username.trim() && config.password));
  const parent = directory?.path.split('/').slice(0, -1).join('/') || '';
  return <Modal open centered title={t('externalStorage.smbConnection')} onCancel={onClose} onOk={() => void create()}
    cancelText={t('mainSider.cancel')} okText={t('mainSider.addSpace')} confirmLoading={pending}
    okButtonProps={{ disabled: !directory || !name.trim() || pending }}
    cancelButtonProps={{ disabled: pending }} closable={!pending} keyboard={!pending} maskClosable={!pending}>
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
      {!connectionId && <SMBFields value={config} disabled={pending} onChange={value => {
        setConfig(value);
        setDirectory(undefined);
        setError(undefined);
      }} />}
      {!directory && <Button onClick={() => void browse('')} loading={pending} disabled={!canTest}>
        {t(connectionId ? 'externalStorage.folderSelection' : 'externalStorage.connectionTest')}
      </Button>}
      {directory && <>
        <label>{t('externalStorage.folderSelection')}</label>
        <div className="storage-folders">
          {directory.path && <Button type="text" disabled={pending} onClick={() => void browse(parent)}>..</Button>}
          {directory.entries.map(folder => <Button key={folder.path} type="text" icon={<FolderOutlined aria-hidden />}
            disabled={pending} onClick={() => void browse(folder.path)}>{folder.name}</Button>)}
        </div>
        <div>{t('externalStorage.currentFolder', { path: directory.path || '/' })}</div>
        <label>{t('directorySetup.spaceNameLabel')}<Input disabled={pending} value={name}
          onChange={(event: ChangeEvent<HTMLInputElement>) => { setNameEdited(true); setName(event.target.value); }} /></label>
        <div>{t('externalStorage.readOnly')}</div>
      </>}
      {error && <Alert type="error" showIcon message={t(error)} />}
    </div>
  </Modal>;
}
