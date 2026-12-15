import { useSyncExternalStore, type ReactNode } from 'react';
import { Drawer } from 'antd';

const narrow = window.matchMedia('(max-width: 928px)');
function subscribe(notify: () => void) {
  narrow.addEventListener('change', notify);
  return () => narrow.removeEventListener('change', notify);
}

interface Props {
  title: string;
  open: boolean;
  onClose: () => void;
  children: ReactNode;
}

export default function SettingsDetail({ title, open, onClose, children }: Props) {
  const mobile = useSyncExternalStore(subscribe, () => narrow.matches);
  if (!mobile) return <aside className="settings-card settings-detail" aria-label={title}>{children}</aside>;
  return <Drawer title={title} open={open} onClose={onClose} size={400}
    destroyOnHidden zIndex={950}>
    <div className="settings-detail">{children}</div>
  </Drawer>;
}
