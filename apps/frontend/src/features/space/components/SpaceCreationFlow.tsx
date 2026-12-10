import { ApartmentOutlined, FolderOutlined } from '@ant-design/icons';
import { Button, Modal } from 'antd';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import RemoteSpaceModal from '@/features/externalStorage/RemoteSpaceModal';
import '@/features/externalStorage/externalStorage.css';
import { useSpaceStore } from '@/stores/spaceStore';
import type { Space } from '../types';
import DirectorySetupModal from './DirectorySetupModal';

interface Props {
  open: boolean;
  canConnectStorage: boolean;
  onClose: () => void;
  onCreated?: (space: Space) => void;
}

export default function SpaceCreationFlow({ open, canConnectStorage, onClose, onCreated }: Props) {
  const { t } = useTranslation();
  const [selected, setSelected] = useState<'local' | 'smb'>();
  function close() {
    setSelected(undefined);
    onClose();
  }
  return <>
    <Modal open={open && selected === undefined} centered footer={null} closable={false} width={320}
      title={<span className="storage-visually-hidden">{t('mainSider.addSpace')}</span>}
      styles={{ header: { margin: 0 } }} onCancel={close}>
      <div className="storage-source-tiles">
        <Button icon={<FolderOutlined aria-hidden />} onClick={() => setSelected('local')}>Local</Button>
        {canConnectStorage && <Button icon={<ApartmentOutlined aria-hidden />} onClick={() => setSelected('smb')}>SMB</Button>}
      </div>
    </Modal>
    <DirectorySetupModal isOpen={open && selected === 'local'} onClose={close} onCreated={onCreated} />
    {open && selected === 'smb' && <RemoteSpaceModal onClose={close} onCreated={async id => {
      await useSpaceStore.getState().fetchSpaces();
      const space = useSpaceStore.getState().spaces.find(item => item.id === id);
      if (space) onCreated?.(space);
    }} />}
  </>;
}
