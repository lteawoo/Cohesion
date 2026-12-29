import { publicLinkAddress } from '@/api/publicLink';
import { useEffect, useState } from 'react';
import { Alert, App, Button, Form, Input, InputNumber, Modal, Space, Typography } from 'antd';
import { useTranslation } from 'react-i18next';
import { manageRequest, type FileRequestLink } from './api';

// Keep Escape inside the dialog even while its entrance animation is running.
function focusTitle(title: HTMLSpanElement | null) {
  if (!title) return;
  const frame = requestAnimationFrame(() => {
    if (!title.closest('[role="dialog"]')?.contains(document.activeElement)) {
      title.focus({ preventScroll: true });
    }
  });
  return () => cancelAnimationFrame(frame);
}

export default function FileRequestManager({ spaceId, spaceName, folder, onClose }: { spaceId: number; spaceName: string; folder: string; onClose: () => void }) {
  const { t } = useTranslation();
  const { message } = App.useApp();
  const [list, setList] = useState<FileRequestLink[]>([]);
  const [ending, setEnding] = useState<FileRequestLink>();
  const [days, setDays] = useState<number | null>(7);
  const [limit, setLimit] = useState<number | null>(1024);
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    const controller = new AbortController();
    void manageRequest(spaceId, folder, { signal: controller.signal }).then(r => r.json()).then(items => {
      if (!controller.signal.aborted) setList(items);
    }).catch(() => { if (!controller.signal.aborted) setError('fileRequest.manageError'); }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [spaceId, folder]);

  async function update(id?: number) {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      if (id === undefined) {
        const response = await manageRequest(spaceId, folder, {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ days, byteLimit: (limit ?? 0) * 1024 * 1024 }),
        });
        const link: FileRequestLink = await response.json();
        setList(prev => [link, ...prev.filter(item => item.id !== link.id)]);
      } else {
        await manageRequest(spaceId, folder, { method: 'DELETE' }, id);
        setList(prev => prev.filter(item => item.id !== id));
        setEnding(undefined);
      }
    } catch (cause) {
      setError(cause instanceof Error && cause.message === 'Cannot identify the request folder on this filesystem'
        ? 'fileRequest.folderIdentityError' : 'fileRequest.manageError');
    }
    finally { setBusy(false); }
  }

  const atRoot = ['', '.'].includes(folder.replace(/^\/+/, ''));
  const target = (link: FileRequestLink) => link.folder && link.folder !== '.' ? link.folder : link.title;
  const details = (link: FileRequestLink) => t('fileRequest.details', {
    date: new Date(link.expires * 1000).toLocaleString(), used: (link.received / 1048576).toFixed(1), limit: link.byteLimit / 1048576,
  });
  if (ending) return <Modal key="confirm" open
    title={<span ref={focusTitle} tabIndex={-1}>{t('fileRequest.confirmEnd')}</span>}
    onCancel={() => { if (!busy) { setEnding(undefined); setError(''); } }}
    onOk={() => void update(ending.id)} confirmLoading={busy} okButtonProps={{ danger: true }}
    okText={t('fileRequest.close')} cancelText={t('folderContent.cancel')}>
    <Typography.Paragraph strong style={{ overflowWrap: 'anywhere' }}>{target(ending)} · #{ending.id}</Typography.Paragraph>
    <Typography.Paragraph>{details(ending)}</Typography.Paragraph>
    <Typography.Text>{t('fileRequest.endImpact')}</Typography.Text>
    {error && <Alert type="error" showIcon title={t(error)} />}
  </Modal>;
  return <Modal key="manage" open onCancel={onClose} footer={null}
    title={<span ref={focusTitle} tabIndex={-1}>{t('fileRequest.manage')}</span>}>
    <Typography.Paragraph style={{ overflowWrap: 'anywhere' }}>{t('fileRequest.destination', { folder: atRoot ? spaceName : folder })}</Typography.Paragraph>
    <Form layout="vertical" onFinish={() => void update()}>
      <Space wrap align="start">
        <Form.Item label={t('fileRequest.days')} htmlFor="request-days">
          <InputNumber id="request-days" min={1} max={365} precision={0} value={days} onChange={setDays} />
        </Form.Item>
        <Form.Item label={t('fileRequest.limit')} htmlFor="request-limit">
          <InputNumber id="request-limit" min={1} max={8589934591} precision={0} value={limit} onChange={setLimit} />
        </Form.Item>
      </Space>
      <Form.Item><Button type="primary" htmlType="submit" loading={busy} disabled={loading || !days || !limit}>{t('fileRequest.create')}</Button></Form.Item>
    </Form>
    {error && <Alert type="error" showIcon title={t(error)} />}
    {list.length > 0 && <Typography.Title level={5}>{t(atRoot ? 'fileRequest.inSpace' : 'fileRequest.inFolder')}</Typography.Title>}
    {list.map(link => {
      const url = publicLinkAddress('/request', link.token, link.publicOrigin);
      return <section key={link.id} style={{ marginTop: 16 }}>
        <Typography.Paragraph strong style={{ overflowWrap: 'anywhere' }}>{target(link)} · #{link.id}</Typography.Paragraph>
        {link.unverifiedFolder && <Alert type="warning" showIcon title={t('fileRequest.unverifiedFolder')} />}
        <Typography.Text>{details(link)}</Typography.Text>
        <Input aria-label={t('fileRequest.link')} value={url} readOnly onFocus={(event: React.FocusEvent<HTMLInputElement>) => event.currentTarget.select()} />
        <Space style={{ marginTop: 8 }}>
          <Button onClick={async () => {
            try { await navigator.clipboard.writeText(url); void message.success(t('fileRequest.copied')); }
            catch { void message.info(t('fileRequest.copyHint')); }
          }}>{t('fileRequest.copy')}</Button>
          <Button danger disabled={busy} onClick={() => { setError(''); setEnding(link); }}>{t('fileRequest.close')}</Button>
        </Space>
      </section>;
    })}
  </Modal>;
}
