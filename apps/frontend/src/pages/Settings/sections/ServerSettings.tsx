import { Switch, Input, InputNumber, Typography, Space, Alert, Button, App } from 'antd';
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
import ServiceSettings from './ServiceSettings';
import SettingGroup from '../components/SettingGroup';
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

  const restartLabel = t(hasChanges ? 'serverSettings.saveRestart' : 'serverSettings.restartButton');
  const handleRestart = async () => {
    modal.confirm({
      title: t('serverSettings.restartTitle'),
      content: t(hasChanges ? 'serverSettings.saveRestartConfirm' : 'serverSettings.restartConfirmContent'),
      okText: restartLabel,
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
          const canTryNewPort = !isDev && !config.httpPortManaged && currentPort !== newPort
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
    <div className="settings-section">
      <SettingSectionHeader title={t('serverSettings.sectionTitle')} />
      <div className="settings-split server-layout">
        <div>
          <SettingGroup title={t('serverSettings.webServerCard')}>
            <div className="settings-row-list">
              <SettingRow
                left={(
                  <Space direction="vertical" size={4}>
                    <label htmlFor="web-server-port">{t('serverSettings.portLabel')}</label>
                    {config.httpPortManaged && <Text type="secondary">{t('serverSettings.dockerPortHint')}</Text>}
                  </Space>
                )}
                right={(
                  <InputNumber
                    id="web-server-port"
                    size="small"
                    min={1}
                    max={65535}
                    value={serverPortValue}
                    onChange={(value: number | null) => {
                      if (value !== null) {
                        updateServerConfig('port', value.toString());
                      }
                    }}
                    disabled={!canWriteServerSettings || config.httpPortManaged}
                    className="settings-port-input"
                  />
                )}
              />
              <div className="settings-public-origin">
                <SettingRow
                  left={<label htmlFor="public-origin">{t('serverSettings.publicOrigin')}</label>}
                  right={(
                    <Input
                      id="public-origin"
                      type="url"
                      className="settings-input-compact"
                      allowClear
                      aria-label={t('serverSettings.publicOrigin')}
                      value={config.publicOrigin ?? ''}
                      placeholder="https://files.example.com"
                      disabled={!canWriteServerSettings}
                      onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                        setConfig({ ...config, publicOrigin: event.target.value });
                        setHasChanges(true);
                      }}
                    />
                  )}
                />
                <details className="settings-disclosure">
                  <summary>{t('serverSettings.originHelp')}</summary>
                  <p>{t('serverSettings.originHint')}</p>
                </details>
              </div>
            </div>
          </SettingGroup>

          <SettingGroup title={t('serverSettings.protocols')}>
            <div className="settings-row-list">
              <div>
                <SettingRow
                  left="WebDAV"
                  right={(
                    <Switch
                      aria-label="WebDAV"
                      checked={server.webdavEnabled}
                      onChange={(checked: boolean) => updateServerConfig('webdavEnabled', checked)}
                      disabled={!canWriteServerSettings}
                    />
                  )}
                />

                {server.webdavEnabled && (
                  <div className="settings-row-details">
                    <SettingRow
                      left={t('serverSettings.pathLabel')}
                      right={<Text code>/dav/</Text>}
                    />
                    <Text type="secondary">
                      {config.httpPortManaged
                        ? t('serverSettings.dockerWebDavHint')
                        : t('serverSettings.httpPortInUse', { port: server.port })}
                    </Text>
                  </div>
                )}
              </div>

              <div>
                <SettingRow
                  left={t('serverSettings.ftpServerCard')}
                  right={(
                    <Switch
                      aria-label={t('serverSettings.ftpServerCard')}
                      checked={server.ftpEnabled}
                      onChange={(checked: boolean) => updateServerConfig('ftpEnabled', checked)}
                      disabled={!canWriteServerSettings}
                    />
                  )}
                />

                {server.ftpEnabled && (
                  <div className="settings-row-details">
                    <SettingRow
                      left={<label htmlFor="ftp-server-port">{t('serverSettings.portLabel')}</label>}
                      right={(
                        <InputNumber
                          id="ftp-server-port"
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
                    <Text type="warning">
                      {t('serverSettings.ftpSecurityWarning')}
                    </Text>
                  </div>
                )}
              </div>

              <div>
                <SettingRow
                  left={t('serverSettings.sftpServerCard')}
                  right={(
                    <Switch
                      aria-label={t('serverSettings.sftpServerCard')}
                      checked={server.sftpEnabled}
                      onChange={(checked: boolean) => updateServerConfig('sftpEnabled', checked)}
                      disabled={!canWriteServerSettings}
                    />
                  )}
                />

                {server.sftpEnabled && (
                  <div className="settings-row-details">
                    <SettingRow
                      left={<label htmlFor="sftp-server-port">{t('serverSettings.portLabel')}</label>}
                      right={(
                        <InputNumber
                          id="sftp-server-port"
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
                  </div>
                )}
              </div>
            </div>
          </SettingGroup>
          <SettingGroup title={t('serverSettings.auditCard')}>
            <SettingRow
              left={(
                <div className="settings-label-stack">
                  <label htmlFor="audit-retention-days">{t('serverSettings.auditRetentionDaysLabel')}</label>
                  <Text type="secondary">{t('serverSettings.auditRetentionDaysHelp')}</Text>
                </div>
              )}
              right={(
                <InputNumber
                  id="audit-retention-days"
                  size="small"
                  min={0}
                  value={config.auditLogRetentionDays}
                  onChange={(value: number | null) => updateAuditLogRetentionDays(value ?? 0)}
                  disabled={!canWriteServerSettings}
                  className="settings-port-input"
                />
              )}
            />
          </SettingGroup>
        </div>
        <div className="server-controls">
          <SettingGroup title={t('serverSettings.apply')}>
            {restartDestination && (
              <a href={restartDestination.href}>
                {t('serverSettings.openRestartPort', { port: restartDestination.port || '80' })}
              </a>
            )}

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
            <Text type="secondary">{t('serverSettings.restartRequired')}</Text>
            <Space wrap>
              <Button
                icon={<SaveOutlined />}
                onClick={handleSave}
                loading={saving}
                disabled={saving || restarting || !canWriteServerSettings || !hasChanges || Boolean(validationError)}
                type="primary"
              >
                {t('serverSettings.save')}
              </Button>
              <Button
                icon={<ReloadOutlined />}
                onClick={handleRestart}
                loading={restarting}
                disabled={saving || restarting || !canWriteServerSettings || Boolean(validationError)}
              >
                {restartLabel}
              </Button>
            </Space>
          </SettingGroup>
          {user?.role === 'admin' && <ServiceSettings writable={canWriteServerSettings} />}
        </div>
      </div>
    </div>
  );
};

export default ServerSettings;
