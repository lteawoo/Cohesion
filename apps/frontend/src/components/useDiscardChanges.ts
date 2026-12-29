import { App } from 'antd';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

export function useDiscardChanges(dirty: boolean, onDirtyChange?: (dirty: boolean) => void) {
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
    window.addEventListener('beforeunload', beforeUnload);
    return () => window.removeEventListener('beforeunload', beforeUnload);
  }, [dirty, onDirtyChange]);

  return (proceed: () => void, losesChanges = dirty) => {
    if (!losesChanges) {
      proceed();
      return;
    }
    modal.confirm({
      title: t('drafts.title'),
      content: t('drafts.description'),
      okText: t('drafts.discard'),
      cancelText: t('drafts.continue'),
      okButtonProps: { danger: true },
      autoFocusButton: 'cancel',
      onOk: proceed,
    });
  };
}
