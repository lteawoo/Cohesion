import { Alert, Button, Popconfirm, Space, Switch, Typography } from 'antd';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { requestService, type ServiceStatus } from '@/api/service';
import { waitForReconnect } from '@/api/config';
import SettingGroup from '../components/SettingGroup';
import SettingRow from '../components/SettingRow';

export default function ServiceSettings({ writable }: { writable: boolean }) {
  const { t } = useTranslation();
  const [status, setStatus] = useState<ServiceStatus>();
  const [feedback, setFeedback] = useState('loading');
  const busy = feedback === 'loading' || feedback === 'pending';

  useEffect(() => {
    let active = true;
    requestService('status').then(result => {
      if (active) {
        setStatus(result);
        setFeedback('');
      }
    }).catch(() => { if (active) setFeedback('failed'); });
    return () => { active = false; };
  }, []);

  async function apply(action: 'restart' | 'autostart' | 'status', enabled?: boolean) {
    setFeedback('pending');
    try {
      let result = await requestService(action, enabled);
      if (action === 'restart') {
        if (!await waitForReconnect()) throw new Error('timeout');
        result = await requestService('status');
      }
      setStatus(result);
      setFeedback(action === 'status' ? '' : action === 'restart' ? 'connected' : 'saved');
    } catch {
      setStatus(undefined);
      setFeedback('failed');
    }
  }

  const text = (key: string) => t('serviceSettings.' + key);
  const external = status && ['homebrew', 'docker'].includes(status.manager);
  const localCommands: string[] = [];
  if (writable && status?.manager === 'systemd' && status.registration === 'registered') {
    if (!status.capabilities.includes('restart')) {
      localCommands.push('sudo systemctl restart cohesion.service');
    }
    if (!status.capabilities.includes('autostart')) {
      if (status.autoStart === 'disabled') localCommands.push('sudo systemctl enable cohesion.service');
      if (status.autoStart === 'boot') localCommands.push('sudo systemctl disable cohesion.service');
    }
  }
  return (
    <SettingGroup title={text('title')}>
      {status && <>
        <SettingRow left={text('manager')} right={text(status.manager)} />
        {external ? <Typography.Text>{text(status.manager + 'Hint')}</Typography.Text> : <>
          <SettingRow left={text('registration')} right={text(status.registration)} />
          {status.registration === 'absent' ? <Typography.Text>{text('install')}</Typography.Text> : <>
            <SettingRow left={text('runtime')} right={text(status.runtime)} />
            <SettingRow left={text('autoStart')} right={
              writable && status.capabilities.includes('autostart') && ['boot', 'disabled'].includes(status.autoStart)
                ? <Switch aria-label={text('autoStart')} checked={status.autoStart === 'boot'} disabled={busy} onChange={(value: boolean) => apply('autostart', value)} />
                : text(status.autoStart)
            } />
            <SettingRow left={text('recovery')} right={text(status.recovery)} />
          </>}
        </>}
      </>}
      {localCommands.length > 0 && (
        <Space orientation="vertical" size="small" style={{ overflowWrap: 'anywhere' }}>
          <Typography.Text type="secondary">{text('localControl')}</Typography.Text>
          {localCommands.map(command => <code key={command}>{command}</code>)}
        </Space>
      )}
      <div role="status">
        {feedback && <Alert type={feedback === 'failed' ? 'error' : busy ? 'info' : 'success'} title={text(feedback)} />}
      </div>
      <Space wrap>
        <Button disabled={busy} onClick={() => apply('status')}>{text('refresh')}</Button>
        {writable && status?.capabilities.includes('restart') &&
          <Popconfirm title={text('confirm')} onConfirm={() => apply('restart')}>
            <Button disabled={busy}>{text('restart')}</Button>
          </Popconfirm>}
      </Space>
    </SettingGroup>
  );
}
