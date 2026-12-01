import { Card, Switch, Input, InputNumber, Typography, Space, Alert, Divider, Button, App } from 'antd';
import { ReloadOutlined, SaveOutlined } from '@ant-design/icons';
import { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import {
  getConfig,
  updateConfig,
  restartServer,
  waitForReconnect,
  type Config,
} from '@/api/config';
import { useAuth } from '@/features/auth/useAuth';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingRow from '../components/SettingRow';
import { useTranslation } from 'react-i18next';

const { Text } = Typography;

function isValidPort(value: number): boolean {
  return Number.isInteger(value) && value >= 1 && value <= 65535;
}

function parsePortValue(value: string): number | null {
  const trimmed = value.trim();
  if (!/^\d+$/.test(trimmed)) {
    return null;
  }

  const parsed = Number.parseInt(trimmed, 10);
  return isValidPort(parsed) ? parsed : null;
}

function getServerConfigValidationError(
  config: Config,
  t: (key: string, options?: Record<string, unknown>) => string
): string | null {
  const server = config.server;
  if (config.publicOrigin?.trim()) {
    try {
      const value = config.publicOrigin.trim();
      const url = new URL(value);
      if (!/^https:\/\/[^/\\?#@%]+\/?$/i.test(value) || url.username || url.password || url.port === '0' ||
        /(^|\.)localhost\.?$|^127\.|^0\.0\.0\.0$|^\[::1?\]$/i.test(url.hostname)) {
        return t('serverSettings.invalidOrigin');
      }
    } catch { return t('serverSettings.invalidOrigin'); }
  }
  const webPort = parsePortValue(server.port);
  if (webPort === null) {
    return t('serverSettings.validationWebPort');
  }

  if (server.ftpEnabled) {
    if (!isValidPort(server.ftpPort)) {
      return t('serverSettings.validationFtpPort');
    }
    if (server.ftpPort === webPort) {
      return t('serverSettings.validationPortConflict');
    }
  }

  if (server.sftpEnabled) {
    if (!isValidPort(server.sftpPort)) {
      return t('serverSettings.validationSftpPort');
    }
    if (server.sftpPort === webPort) {
      return t('serverSettings.validationPortConflict');
    }
    if (server.ftpEnabled && server.sftpPort === server.ftpPort) {
      return t('serverSettings.validationPortConflict');
    }
  }

  if (!Number.isInteger(config.auditLogRetentionDays) || config.auditLogRetentionDays < 0) {
    return t('serverSettings.validationAuditRetentionDays');
  }

  return null;
}

const ServerSettings = () => {
  const { t } = useTranslation();
  const { message, modal } = App.useApp();
  const { user } = useAuth();
  const firstServerPort = useRef<string | null>(null);
  const [config, setConfig] = useState<Config | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [restartDestination, setRestartDestination] = useState<URL | null>(null);
  const [restarting, setRestarting] = useState(false);
  const [hasChanges, setHasChanges] = useState(false);
  const canWriteServerSettings = user?.permissions?.includes('server.config.write') ?? false;

  // 개발 모드 여부
  const isDev = import.meta.env.DEV;
  const validationError = useMemo(
    () => (config ? getServerConfigValidationError(config, (key, options) => String(t(key, options))) : null),
    [config, t]
  );

  const loadConfig = useCallback(async () => {
    try {
      const data = await getConfig();
      firstServerPort.current ??= data.server.port;
      setConfig(data);
      setHasChanges(false);
    } catch {
      message.error(t('serverSettings.loadFailed'));
    } finally {
      setLoading(false);
    }
  }, [message, t]);

  // 초기 설정 로드
  useEffect(() => {
    loadConfig();
  }, [loadConfig]);

  const handleSave = async () => {
    if (!config || !canWriteServerSettings) return;
    if (validationError) {
      message.error(validationError);
      return;
    }

    setSaving(true);
    try {
      await updateConfig(config);
      message.success(t('serverSettings.saveSuccess'));
      setHasChanges(false);
    } catch (error) {
      message.error(error instanceof Error ? error.message : t('serverSettings.saveFailed'));
    } finally {
      setSaving(false);
    }
  };

  const handleRestart = async () => {
    modal.confirm({
      title: t('serverSettings.restartTitle'),
      content: t('serverSettings.restartConfirmContent'),
      okText: t('serverSettings.restartButton'),
      cancelText: t('serverSettings.cancel'),
      onOk: async () => {
        if (!config || !canWriteServerSettings) return;
        if (hasChanges && validationError) {
          message.error(validationError);
          return;
        }

        setRestartDestination(null);
        setRestarting(true);
        try {
          // 먼저 저장
          if (hasChanges) {
            await updateConfig(config);
          }

          const restartResponse = await restartServer();

          message.loading({
            content: t('serverSettings.restartAccepted'),
            key: 'restart',
            duration: 0,
          });

          // 잠시 대기 (서버가 종료될 시간)
          await new Promise(resolve => setTimeout(resolve, 2000));
          message.loading({
            content: t('serverSettings.restartInProgress'),
            key: 'restart',
            duration: 0,
          });

          const currentPort = window.location.port || (window.location.protocol === 'https:' ? '443' : '80');
          const newPort = restartResponse.newPort;
          // A reverse proxy may keep serving the public origin on a different port.
          const canTryNewPort = !isDev && currentPort !== newPort
            && window.location.protocol === 'http:' && parsePortValue(newPort) !== null;
          const directPortChange = canTryNewPort && currentPort === firstServerPort.current;
          const sameOrigin = await waitForReconnect(directPortChange ? 3 : undefined);
          if (sameOrigin) {
            message.success({ content: t('serverSettings.restartReconnectSucceeded'), key: 'restart' });
            setTimeout(() => window.location.reload(), 500);
          } else if (directPortChange) {
            message.loading({
              content: t('serverSettings.restartRedirectingOnPort', { port: newPort }),
              key: 'restart',
              duration: 0,
            });
            const destination = new URL(window.location.href);
            destination.port = newPort;
            setTimeout(() => window.location.assign(destination.href), 1000);
          } else {
            if (canTryNewPort) {
              const destination = new URL(window.location.href);
              destination.port = newPort;
              setRestartDestination(destination);
            }
            message.error({ content: t('serverSettings.restartReconnectFailed'), key: 'restart' });
          }
        } catch (error) {
          message.error({
            content: t('serverSettings.restartRequestFailed', {
              error: error instanceof Error ? error.message : t('serverSettings.unknownError'),
            }),
            key: 'restart',
          });
        } finally {
          setRestarting(false);
        }
      },
    });
  };

  const updateServerConfig = <K extends keyof Config['server']>(
    key: K,
    value: Config['server'][K]
  ) => {
    if (!config || !canWriteServerSettings) return;
    setConfig({
      ...config,
      server: {
        ...config.server,
        [key]: value,
      },
    });
    setHasChanges(true);
  };

  const updateAuditLogRetentionDays = (value: number) => {
    if (!config || !canWriteServerSettings) return;
    setConfig({
      ...config,
      auditLogRetentionDays: value,
    });
    setHasChanges(true);
  };

  if (loading || !config) {
    return <div>{t('serverSettings.loading')}</div>;
  }

  const { server } = config;
  const serverPortValue = parsePortValue(server.port);

  return (
    <Space vertical size="small" className="settings-section">
      <SettingSectionHeader title={t('serverSettings.sectionTitle')} subtitle={t('serverSettings.sectionSubtitle')} />
      {restartDestination && (
        <a href={restartDestination.href}>
          {t('serverSettings.openRestartPort', { port: restartDestination.port || '80' })}
        </a>
      )}

      <Alert
        title={t('serverSettings.restartRequired')}
        type="warning"
        showIcon
        className="settings-alert-compact"
      />

      {validationError && (
        <Alert
          title={validationError}
          type="error"
          showIcon
          className="settings-alert-compact"
        />
      )}

      {!canWriteServerSettings && (
        <Text type="secondary">{t('serverSettings.readOnlyHint')}</Text>
      )}

      <Space size="small">
        <Button
          icon={<SaveOutlined />}
          onClick={handleSave}
          loading={saving}
          disabled={!canWriteServerSettings || !hasChanges || Boolean(validationError)}
          size="small"
          type="primary"
        >
          {t('serverSettings.save')}
        </Button>
        <Button
          icon={<ReloadOutlined />}
          onClick={handleRestart}
          loading={restarting}
          disabled={!canWriteServerSettings || Boolean(validationError)}
          size="small"
        >
          {t('serverSettings.restartButton')}
        </Button>
      </Space>

      <Card title={t('serverSettings.webServerCard')} size="small">
        <Space vertical size="small" className="settings-stack-full">
          <SettingRow
            left={<Text strong>{t('serverSettings.portLabel')}</Text>}
            right={(
              <InputNumber
                size="small"
                min={1}
                max={65535}
                value={serverPortValue}
                onChange={(value: number | null) => {
                  if (value !== null) {
                    updateServerConfig('port', value.toString());
                  }
                }}
                disabled={!canWriteServerSettings}
                className="settings-port-input"
              />
            )}
          />
        </Space>
      </Card>

      <Card title={t('serverSettings.publicOrigin')} size="small">
        <Space vertical size="small" style={{ width: '100%' }}>
          <Input type="url" allowClear aria-label={t('serverSettings.publicOrigin')} value={config.publicOrigin ?? ''}
            placeholder="https://files.example.com" disabled={!canWriteServerSettings}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              setConfig({ ...config, publicOrigin: event.target.value });
              setHasChanges(true);
            }} />
          <Text type="secondary">{t('serverSettings.originHint')}</Text>
        </Space>
      </Card>

      <Card title="WebDAV" size="small">
        <Space vertical size="small" className="settings-stack-full">
          <SettingRow
            left={<Text strong>{t('serverSettings.enabledLabel')}</Text>}
            right={(
              <Switch
                checked={server.webdavEnabled}
                onChange={(checked: boolean) => updateServerConfig('webdavEnabled', checked)}
                disabled={!canWriteServerSettings}
              />
            )}
          />

          {server.webdavEnabled && (
            <>
              <Divider className="settings-divider-compact" />
              <SettingRow
                left={<Text strong>{t('serverSettings.pathLabel')}</Text>}
                right={<Text code>/dav/</Text>}
              />
              <Text type="secondary" className="settings-text-xs">
                {t('serverSettings.httpPortInUse', { port: server.port })}
              </Text>
            </>
          )}
        </Space>
      </Card>

      <Card title={t('serverSettings.ftpServerCard')} size="small">
        <Space vertical size="small" className="settings-stack-full">
          <SettingRow
            left={<Text strong>{t('serverSettings.enabledLabel')}</Text>}
            right={(
              <Switch
                checked={server.ftpEnabled}
                onChange={(checked: boolean) => updateServerConfig('ftpEnabled', checked)}
                disabled={!canWriteServerSettings}
              />
            )}
          />

          {server.ftpEnabled && (
            <>
              <Divider className="settings-divider-compact" />
              <SettingRow
                left={<Text strong>{t('serverSettings.portLabel')}</Text>}
                right={(
                  <InputNumber
                    size="small"
                    min={1}
                    max={65535}
                    value={server.ftpPort}
                    onChange={(value: number | null) => {
                      if (value !== null) {
                        updateServerConfig('ftpPort', value);
                      }
                    }}
                    disabled={!canWriteServerSettings}
                    className="settings-port-input"
                  />
                )}
              />
              <Text type="warning" className="settings-text-xs">
                {t('serverSettings.ftpSecurityWarning')}
              </Text>
            </>
          )}
        </Space>
      </Card>

      <Card title={t('serverSettings.sftpServerCard')} size="small">
        <Space vertical size="small" className="settings-stack-full">
          <SettingRow
            left={<Text strong>{t('serverSettings.enabledLabel')}</Text>}
            right={(
              <Switch
                checked={server.sftpEnabled}
                onChange={(checked: boolean) => updateServerConfig('sftpEnabled', checked)}
                disabled={!canWriteServerSettings}
              />
            )}
          />

          {server.sftpEnabled && (
            <>
              <Divider className="settings-divider-compact" />
              <SettingRow
                left={<Text strong>{t('serverSettings.portLabel')}</Text>}
                right={(
                  <InputNumber
                    size="small"
                    min={1}
                    max={65535}
                    value={server.sftpPort}
                    onChange={(value: number | null) => {
                      if (value !== null) {
                        updateServerConfig('sftpPort', value);
                      }
                    }}
                    disabled={!canWriteServerSettings}
                    className="settings-port-input"
                  />
                )}
              />
            </>
          )}
        </Space>
      </Card>

      <Card title={t('serverSettings.auditCard')} size="small">
        <Space vertical size="small" className="settings-stack-full">
          <SettingRow
            left={<Text strong>{t('serverSettings.auditRetentionDaysLabel')}</Text>}
            right={(
              <InputNumber
                size="small"
                min={0}
                value={config.auditLogRetentionDays}
                onChange={(value: number | null) => updateAuditLogRetentionDays(value ?? 0)}
                disabled={!canWriteServerSettings}
                className="settings-port-input"
              />
            )}
          />
          <Text type="secondary" className="settings-text-xs">
            {t('serverSettings.auditRetentionDaysHelp')}
          </Text>
        </Space>
      </Card>

    </Space>
  );
};

export default ServerSettings;
