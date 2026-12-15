import { useCallback, useEffect, useRef, useState } from 'react';
import { DownOutlined, UpOutlined } from '@ant-design/icons';
import { Button, Tag } from 'antd';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router';
import { apiFetch } from '@/api/client';
import SettingSectionHeader from '../components/SettingSectionHeader';

interface Tool {
  id: string;
  binaries: { name: string; version?: string; path?: string }[];
  capabilities: Record<string, boolean>;
  canInstall: boolean;
  channel: string;
  os: string;
}

export default function ExternalToolsSettings() {
  const { t } = useTranslation();
  const { hash } = useLocation();
  const [expanded, setExpanded] = useState<string | undefined>(hash?.slice(1) || undefined);
  const [tools, setTools] = useState<Tool[]>([]);
  const [busy, setBusy] = useState('');
  const [notice, setNotice] = useState('');
  const request = useRef<AbortController | null>(null);
  const load = useCallback(async (id?: string, action?: 'install' | 'recheck') => {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(action || 'load');
    setNotice('');
    try {
      const url = '/api/external-tools' + (action ? '/' + id + '/' + action : '');
      const response = await apiFetch(url, {
        signal: controller.signal, method: action ? 'POST' : 'GET', cache: 'no-store',
      });
      if (!response.ok) throw new Error();
      const data: Tool[] = await response.json();
      if (!controller.signal.aborted) {
        setTools(data);
        if (action) setNotice(action === 'install' ? 'installed' : 'checked');
      }
    } catch {
      if (!controller.signal.aborted) setNotice(action === 'install' ? 'installError' : 'loadError');
    } finally {
      if (request.current === controller) {
        request.current = null;
        setBusy('');
      }
    }
  }, []);
  useEffect(() => {
    void load();
    return () => {
      request.current?.abort();
      request.current = null;
    };
  }, [load]);
  return <div className="settings-section settings-section--compact">
    <SettingSectionHeader title={t('settingsPage.sections.externalTools')} />
    {busy === 'load' && <p role="status">{t('processing.loading')}</p>}
    {tools.map(tool => {
      const statuses = Object.values(tool.capabilities);
      const state = statuses.every(Boolean) ? 'ready' : statuses.some(Boolean) ? 'partial' : 'unavailable';
      const open = expanded === undefined ? tools.length === 1 : expanded === tool.id;
      const title = t('tools.' + tool.id, { defaultValue: tool.id });
      return <section key={tool.id} className="settings-card external-tool">
        <button type="button" className="external-tool-summary" aria-expanded={open}
          onClick={() => setExpanded(open ? '' : tool.id)}>
          <span><strong>{title}</strong><small>{t('tools.' + tool.id + 'Purpose')}</small></span>
          <Tag color={state === 'ready' ? 'success' : state === 'partial' ? 'warning' : 'default'}>
            {t('tools.' + state)}
          </Tag>
          {open ? <UpOutlined /> : <DownOutlined />}
        </button>
        {open && <div className="external-tool-detail">
          <h3>{t('tools.capabilities')}</h3>
          <dl>{Object.entries(tool.capabilities).map(([key, available]) => <div key={key}>
            <dt>{t('tools.' + key)}</dt><dd>{t(available ? 'tools.ready' : 'tools.unavailable')}</dd>
          </div>)}</dl>
          <h3>{t('tools.executables')}</h3>
          <dl>{tool.binaries.map(binary => <div key={binary.name}>
            <dt>{binary.name}</dt><dd>{binary.version || t(binary.path ? 'tools.broken' : 'tools.missing')}
              {binary.path && <small><bdi>{binary.path}</bdi></small>}</dd>
          </div>)}</dl>
          {tool.canInstall ? <p>{t('tools.managedHint')}</p> :
            (tool.os !== 'windows' || state !== 'ready') && <p>{t(tool.os === 'darwin' ? 'tools.macHint' : tool.os === 'windows' ? 'tools.winHint' : 'tools.systemHint')}</p>}
          <div className="processing-controls">
            {tool.canInstall && <Button size="small" loading={busy === 'install'} disabled={!!busy}
              onClick={() => void load(tool.id, 'install')}>{t('tools.install')}</Button>}
            <Button size="small" loading={busy === 'recheck'} disabled={!!busy}
              onClick={() => void load(tool.id, 'recheck')}>{t('tools.recheck')}</Button>
          </div>
        </div>}
      </section>;
    })}
    {!busy && !tools.length && !notice && <p role="status">{t('tools.unavailable')}</p>}
    {notice && <p role={notice.endsWith('Error') ? 'alert' : 'status'}>{t('tools.' + notice)}
      {!tools.length && <Button size="small" onClick={() => void load()}>{t('processing.reload')}</Button>}
    </p>}
  </div>;
}
