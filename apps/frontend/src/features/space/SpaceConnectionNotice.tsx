import { DisconnectOutlined, LoadingOutlined, WarningFilled } from '@ant-design/icons';
import { App, Button, Modal, Tooltip, theme } from 'antd';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { apiFetch } from '@/api/client';
import { useAuth } from '@/features/auth/useAuth';
import { trackCheck, useConnectionStore, type Connection } from '@/stores/connectionStore';
import type { Space } from './types';

interface Props {
  space: Space;
  banner?: boolean;
}

export function SpaceConnectionNotice(props: Props) {
  const state = useConnectionStore(store => store.states[props.space.id]);
  if (!state || props.space.source_kind) return null;
  return <ConnectionAction key={state} {...props} state={state} />;
}

function ConnectionAction({ space, banner, state }: Props & { state: Connection }) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const { message, modal } = App.useApp();
  const admin = useAuth().user?.role === 'admin';
  const [busy, setBusy] = useState(false);
  const [confirmation, setConfirmation] = useState<{ path: string; token: string }>();
  const checking = state === 'checking';
  const paused = state === 'paused';
  const offline = state === 'offline';
  const detail = t(`spaceConnection.${state}`);
  const action = paused ? t('indexing.details') : t(offline ? 'spaceConnection.retry' : 'spaceConnection.reconnect');
  const contact = t('spaceConnection.contact');
  const label = checking ? detail : detail + ' ' + (admin ? action : contact);
  const url = '/api/library/connection?id=' + space.id;

  async function submit(confirmedToken?: string) {
    setBusy(true);
    try {
      const response = await apiFetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(confirmedToken ? { token: confirmedToken } : { retry: true }),
      });
      if (!response.ok) throw new Error();
      trackCheck(space.id, result => {
        if (result === 'restored') void message.success(t('spaceConnection.restored', { name: space.space_name }));
        else void message.warning(t(`spaceConnection.${result}`));
      });
    } catch {
      void message.error(t('spaceConnection.failed'));
    } finally {
      setConfirmation(undefined);
      setBusy(false);
    }
  }

  async function open() {
    if (checking || busy) return;
    if (!admin) {
      modal.info({ title: space.space_name, content: label });
      return;
    }
    if (paused) {
      window.open('/settings/processing?space=' + space.id, '_blank', 'noopener,noreferrer');
      return;
    }
    if (offline) return submit();
    setBusy(true);
    try {
      const response = await apiFetch(url, { cache: 'no-store' });
      // The original disk may have returned since the last scan. Retry cannot rebind.
      if (response.status === 409) return await submit();
      if (!response.ok) throw new Error();
      const data = await response.json();
      if (!data.path || !data.token) throw new Error();
      setConfirmation(data);
    } catch {
      void message.error(t('spaceConnection.failed'));
    } finally {
      setBusy(false);
    }
  }

  const Icon = checking ? LoadingOutlined : offline ? DisconnectOutlined : WarningFilled;
  const color = checking ? token.colorPrimary : offline ? token.colorError : token.colorWarning;
  return (
    <>
      {banner ? (
        <div role="status" data-selection-exclude="true" onClick={e => e.stopPropagation()}
          style={{ display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0, padding: '8px 12px',
            borderRadius: token.borderRadiusLG, background: checking ? token.colorInfoBg : offline ? token.colorErrorBg : token.colorWarningBg }}>
          <Icon style={{ color }} />
          <span style={{ flex: 1 }}>{detail}{!admin && !checking && ' ' + contact}</span>
          {admin && !checking && <Button size="small" loading={busy} onClick={open}>{action}</Button>}
        </div>
      ) : (
        <Tooltip title={confirmation || busy ? null : label}>
          <Button type="text" size="small" aria-label={space.space_name + ' · ' + label} aria-disabled={checking}
            loading={busy} onClick={open} icon={<Icon />} style={{ color, flexShrink: 0 }} />
        </Tooltip>
      )}
      {confirmation && <Modal open title={t('spaceConnection.title')} okText={action} cancelText={t('spaceConnection.cancel')}
        confirmLoading={busy} onCancel={() => !busy && setConfirmation(undefined)} onOk={() => submit(confirmation.token)}>
        <p>{t('spaceConnection.verify', { name: space.space_name })}</p>
        <div dir="ltr" style={{ overflowWrap: 'anywhere', background: token.colorFillQuaternary, padding: 12, borderRadius: token.borderRadius }}>
          <code>{confirmation.path}</code>
        </div>
        <p>{t('spaceConnection.impact')}</p>
      </Modal>}
    </>
  );
}
