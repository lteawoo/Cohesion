import { App } from 'antd';
import { createContext, useContext, useEffect } from 'react';
import { useTranslation } from 'react-i18next';

export const DraftHistoryContext = createContext<{
  register: () => () => void;
  setConfirming: (open: boolean) => void;
} | null>(null);

export function useDiscardChanges(dirty: boolean, onDirtyChange?: (dirty: boolean) => void) {
  const history = useContext(DraftHistoryContext);
  const { t } = useTranslation();
  const { modal } = App.useApp();

  useEffect(() => {
    if (!dirty) return;
    if (onDirtyChange) {
      onDirtyChange(true);
      return () => onDirtyChange(false);
    }

    const beforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = true;
    };
    const unregister = history?.register();
    window.addEventListener('beforeunload', beforeUnload);
    return () => {
      unregister?.();
      window.removeEventListener('beforeunload', beforeUnload);
    };
  }, [dirty, onDirtyChange, history]);

  return (proceed: () => void, losesChanges = dirty, cancel?: () => void) => {
    if (!losesChanges) {
      proceed();
      return;
    }
    history?.setConfirming(true);
    modal.confirm({
      title: t('drafts.title'),
      content: t('drafts.description'),
      okText: t('drafts.discard'),
      cancelText: t('drafts.continue'),
      okButtonProps: { danger: true },
      autoFocusButton: 'cancel',
      onOk: () => {
        history?.setConfirming(false);
        proceed();
      },
      onCancel: () => {
        history?.setConfirming(false);
        cancel?.();
      },
    });
  };
}
