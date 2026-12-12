import { useCallback, useEffect, useRef } from 'react';
import { App, Radio, Space as AntSpace, Typography } from 'antd';
import { useTranslation } from 'react-i18next';
import type { TrashConflictPolicy } from './transferOperationsShared';

export function useTrashConflictPolicy(scope: string) {
  const { modal } = App.useApp();
  const { t } = useTranslation();
  const dismiss = useRef<(() => void) | null>(null);

  const activeScope = useRef<string | null>(null);
  useEffect(() => {
    activeScope.current = scope;
    return () => {
      activeScope.current = null;
      dismiss.current?.();
    };
  }, [scope]);

  return useCallback((conflictCount: number): Promise<TrashConflictPolicy | null> => {
    if (activeScope.current !== scope) return Promise.resolve(null);
    dismiss.current?.();
    return new Promise((resolve) => {
      let selectedPolicy: TrashConflictPolicy = 'overwrite';
      const settle = (policy: TrashConflictPolicy | null) => {
        if (dismiss.current === closeDialog) dismiss.current = null;
        resolve(policy);
      };
      const closeDialog = () => {
        settle(null);
        dialog.destroy();
      };
      const dialog = modal.confirm({
        title: t('trashExplorer.conflictPolicyTitle'),
        content: (
          <AntSpace direction="vertical" size={12} style={{ width: '100%' }}>
            <Typography.Text>
              {t('trashExplorer.conflictDetected', { count: conflictCount })}
            </Typography.Text>
            <Typography.Text type="secondary">
              {t('trashExplorer.conflictPolicyDescription')}
            </Typography.Text>
            <Radio.Group
              defaultValue="overwrite"
              onChange={(event) => {
                selectedPolicy = event.target.value as TrashConflictPolicy;
              }}
            >
              <AntSpace direction="vertical" size={8}>
                <Radio value="overwrite">{t('trashExplorer.overwrite')}</Radio>
                <Radio value="rename">{t('trashExplorer.rename')}</Radio>
                <Radio value="skip">{t('trashExplorer.skip')}</Radio>
              </AntSpace>
            </Radio.Group>
          </AntSpace>
        ),
        okText: t('trashExplorer.apply'),
        cancelText: t('trashExplorer.stopRestore'),
        onOk: () => settle(selectedPolicy),
        onCancel: () => settle(null),
        afterClose: () => settle(null),
      });
      dismiss.current = closeDialog;
    });
  }, [modal, scope, t]);
}
