import { WarningFilled } from '@ant-design/icons';
import { useAuth } from '@/features/auth/useAuth';
import { useConnectionStore } from '@/stores/connectionStore';
import { useState } from 'react';
import MobileAccess from './MobileAccess';
import { App, Button, Popover, theme } from 'antd';
import { useServerStatus } from '@/features/status/hooks/useServerStatus';
import { useUpdateCheck } from '@/features/status/hooks/useUpdateCheck';
import type { ProtocolStatus, UpdateCheckResponse } from '@/features/status/types';
import { useTranslation } from 'react-i18next';

const PROTOCOL_LABELS: Record<string, string> = {
  http: 'WEB',
  webdav: 'WebDAV',
  ftp: 'FTP',
  sftp: 'SFTP',
};
const PROTOCOL_ORDER = ['http', 'webdav', 'ftp', 'sftp'] as const;

function StatusDot({ color, size = 8 }: { color: string; size?: number }) {
  return (
    <span
      style={{
        display: 'inline-block',
        width: size,
        height: size,
        borderRadius: '50%',
        backgroundColor: color,
      }}
    />
  );
}

function getStatusColor(
  status: ProtocolStatus['status'] | string,
  colors: {
    healthy: string;
    unhealthy: string;
    unavailable: string;
  }
) {
  switch (status) {
    case 'healthy':
      return colors.healthy;
    case 'unhealthy':
      return colors.unhealthy;
    case 'unavailable':
      return colors.unavailable;
    default:
      return colors.unavailable;
  }
}

function getSimpleStatusLabel(status: ProtocolStatus['status'] | string, t: (key: string) => unknown) {
  if (status === 'healthy') {
    return String(t('serverStatus.binaryStatus.normal'));
  }
  return String(t('serverStatus.binaryStatus.stopped'));
}

function normalizeProtocolPath(path?: string) {
  if (!path) {
    return '';
  }

  const trimmed = path.trim();
  if (trimmed === '' || trimmed === '/') {
    return '';
  }

  return trimmed.replace(/\/+$/, '');
}

async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // continue to fallback
  }

  try {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    document.body.appendChild(textarea);
    textarea.focus();
    textarea.select();
    const copied = document.execCommand('copy');
    document.body.removeChild(textarea);
    return copied;
  } catch {
    return false;
  }
}

function PopoverContent({
  protocols,
  hosts,
  onOpenPhone,
  updateInfo,
}: {
  protocols: Record<string, ProtocolStatus>;
  hosts?: string[];
  onOpenPhone: () => void;
  updateInfo: UpdateCheckResponse | null;
}) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const orderedProtocolEntries = [
    ...PROTOCOL_ORDER.filter((key) => protocols[key] !== undefined).map((key) => [key, protocols[key]] as const),
    ...Object.entries(protocols).filter(([key]) => !PROTOCOL_ORDER.includes(key as (typeof PROTOCOL_ORDER)[number])),
  ];
  const statusColors = {
    healthy: token.colorSuccess,
    unhealthy: token.colorError,
    unavailable: token.colorTextTertiary,
  };
  const webUrl = `${window.location.origin}/`;
  const webPort = window.location.port || (window.location.protocol === 'https:' ? '443' : '80');
  const protocol = window.location.protocol;
  const webUrls = (() => {
    if (!hosts || hosts.length === 0) {
      return [webUrl];
    }

    const urls = hosts.map((host) => {
      const portSeparatorIndex = host.lastIndexOf(':');
      const hostname = portSeparatorIndex === -1 ? host : host.slice(0, portSeparatorIndex);
      return `${protocol}//${hostname}:${webPort}/`;
    });

    return [...new Set(urls)];
  })();
  const versionText = updateInfo?.currentVersion ?? 'dev';
  const updateStatusText = updateInfo
    ? (updateInfo.error
      ? t('serverStatus.updateStatusUnknown')
      : (updateInfo.updateAvailable ? t('serverStatus.updateStatusUpdate') : t('serverStatus.updateStatusLatest')))
    : t('serverStatus.updateStatusUnknown');

  return (
    <div style={{ minWidth: 180 }}>
      <Button size="small" onClick={onOpenPhone} style={{ marginBottom: 8 }}>{t('serverStatus.openOnPhone')}</Button>
      <div style={{ fontSize: 12, color: token.colorTextSecondary, marginBottom: 8 }}>
        {t('serverStatus.hosts')}
      </div>
      {webUrls.map((url) => (
        <div key={url} style={{ padding: '2px 0' }}>
          <button
            type="button"
            className="allow-native-context-menu"
            onClick={async () => {
              const copied = await copyTextToClipboard(url);
              if (copied) {
                message.success(t('serverStatus.hostCopied'));
                return;
              }
              message.error(t('serverStatus.hostCopyFailed'));
            }}
            title={t('serverStatus.copyHostAddress')}
            style={{
              padding: 0,
              border: 0,
              background: 'transparent',
              fontSize: 12,
              color: token.colorTextSecondary,
              cursor: 'pointer',
              textAlign: 'left',
            }}
          >
            {url}
          </button>
        </div>
      ))}
      <div style={{ fontSize: 12, color: token.colorTextSecondary, marginTop: 12, marginBottom: 8 }}>
        {t('serverStatus.protocols')}
      </div>
      {orderedProtocolEntries.map(([key, proto]) => {
        const displayPort = key === 'http' ? webPort : proto.port;
        const displayPath = normalizeProtocolPath(proto.path);
        const statusLabel = getSimpleStatusLabel(proto.status, t);

        return (
          <div
            key={key}
            style={{
              padding: '4px 0',
            }}
          >
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <StatusDot color={getStatusColor(proto.status, statusColors)} />
                <span style={{ fontSize: 13 }}>{PROTOCOL_LABELS[key] || key}</span>
                {displayPort && (
                  <span style={{ fontSize: 11, color: token.colorTextTertiary }}>
                    :{displayPort}{displayPath}
                  </span>
                )}
              </div>
              <span style={{ fontSize: 12, color: token.colorTextSecondary }}>
                {statusLabel}
              </span>
            </div>
          </div>
        );
      })}
      <div style={{ fontSize: 12, color: token.colorTextSecondary, marginTop: 12 }}>
        {versionText} - {updateStatusText}
      </div>
    </div>
  );
}

export default function ServerStatus() {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const { status, isServerUp } = useServerStatus();
  const { updateInfo } = useUpdateCheck();

  const [phoneOpen, setPhoneOpen] = useState(false);
  const alerts = useConnectionStore(store => store.adminAlerts);
  const admin = useAuth().user?.role === 'admin';
  const alertLabel = t('diagnostics.attention', { count: alerts });
  const dotColor = isServerUp ? token.colorSuccess : token.colorError;

  return (
    <>
    {admin && alerts > 0 && <a className="processing-alert-link" href="/settings/processing" target="_blank" rel="noopener noreferrer"
      aria-label={alertLabel} title={alertLabel} style={{ color: token.colorWarningText, padding: 8 }}>
      <WarningFilled />
    </a>}
    <Popover
      content={
        status?.protocols ? (
          <PopoverContent protocols={status.protocols} hosts={status.hosts} onOpenPhone={() => setPhoneOpen(true)} updateInfo={updateInfo} />
        ) : (
          <div style={{ fontSize: 12, color: token.colorTextSecondary }}>
            {t('serverStatus.connectionUnavailable')}
          </div>
        )
      }
      trigger={['hover', 'click']}
      placement="bottom"
      arrow={{ pointAtCenter: true }}
    >
      <button type="button"
        style={{
          background: 'transparent', border: 0, color: 'inherit', font: 'inherit',
          display: 'flex',
          alignItems: 'center',
          gap: 6,
          cursor: 'pointer',
          lineHeight: 'normal',
          height: 'auto',
          padding: '4px 0',
        }}
      >
        <StatusDot color={dotColor} />
        <span style={{ fontSize: 13, color: token.colorTextSecondary, lineHeight: 'normal' }}>
          {t('serverStatus.triggerLabel')}
        </span>
        {updateInfo?.updateAvailable && (
          <span
            style={{
              fontSize: 11,
              color: token.colorWarningText,
              background: token.colorWarningBg,
              border: `1px solid ${token.colorWarningBorder}`,
              borderRadius: 999,
              padding: '0 6px',
              lineHeight: '16px',
            }}
          >
            {t('serverStatus.updateBadge')}
          </span>
        )}
      </button>
    </Popover>
    {phoneOpen && <MobileAccess hosts={status?.hosts ?? []} onClose={() => setPhoneOpen(false)} />}
    </>
  );
}
