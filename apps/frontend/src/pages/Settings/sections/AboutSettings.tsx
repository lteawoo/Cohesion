import { useAuth } from '@/features/auth/useAuth';
import { App, Button, Descriptions, Space, Typography } from 'antd';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingGroup from '../components/SettingGroup';
import { useUpdateCheck } from '@/features/status/hooks/useUpdateCheck';
import { useSystemVersion } from '@/features/status/hooks/useSystemVersion';
import { useSelfUpdate } from '@/features/status/hooks/useSelfUpdate';

const { Text } = Typography;
const REPO_URL = 'https://github.com/lteawoo/Cohesion';

export default function AboutSettings() {
  const { t, i18n } = useTranslation();
  const { message } = App.useApp();
  const { updateInfo, isLoading, refetch: checkRelease } = useUpdateCheck();
  const { versionInfo, refetch: checkVersion } = useSystemVersion();
  const { user } = useAuth();
  const canRead = user?.permissions.includes('server.config.read') ?? false;
  const canWrite = user?.permissions.includes('server.config.write') ?? false;
  const { status: selfUpdateStatus, isStarting, isUpdating, startUpdate } = useSelfUpdate(canRead);
  const runtimeOs = versionInfo?.os ?? '';
  const installChannel = versionInfo?.installChannel ?? 'direct';

  const busy = isStarting || isUpdating;
  const wasUpdating = useRef(false);
  useEffect(() => {
    if (wasUpdating.current && !busy) {
      void checkVersion();
      void checkRelease();
    }
    wasUpdating.current = busy;
  }, [busy, checkVersion, checkRelease]);

  const currentVersion = versionInfo?.version ?? updateInfo?.currentVersion;
  const latestVersion = updateInfo?.latestVersion;
  const known = !!latestVersion && !updateInfo.error;
  const sameVersion = known && currentVersion?.replace(/^v/, '') === latestVersion.replace(/^v/, '');
  const available = known && updateInfo.updateAvailable && !sameVersion;
  const history = selfUpdateStatus?.operation === 'update' &&
    ['succeeded', 'failed'].includes(selfUpdateStatus.state) ? selfUpdateStatus : null;
  const updated = history?.updatedAt ? new Date(history.updatedAt) : null;
  const heading = busy ? t('aboutSettings.updateInProgress')
    : !known ? t(isLoading ? 'aboutSettings.checking' : 'aboutSettings.checkFailed')
    : available ? t('aboutSettings.availableTitle', { version: latestVersion })
    : t(sameVersion ? 'aboutSettings.currentTitle' : 'aboutSettings.publishedTitle', { version: latestVersion });
  const isHomebrewInstall = installChannel === 'homebrew';
  const isPackageInstall = installChannel === 'package';
  const isSystemdInstall = installChannel === 'systemd';
  const isMacOS = runtimeOs === 'darwin';
  const canStartUpdate =
    canWrite && !!versionInfo?.os && !!currentVersion && currentVersion !== 'dev' && !isMacOS && !isHomebrewInstall && !isPackageInstall && !isSystemdInstall;


  const handleStartUpdate = async (force: boolean) => {
    try {
      await startUpdate(force);
      message.info(force ? t('aboutSettings.reinstallStartHint') : t('aboutSettings.updateStartHint'));
    } catch (error) {
      message.error((error as Error).message || t('aboutSettings.updateFailed'));
    }
  };

  return (
    <div className="settings-section settings-section--compact">
      <SettingSectionHeader title={t('aboutSettings.sectionTitle')} />

      <SettingGroup title={t('aboutSettings.cardTitle')}>
        <div className="update-panel">
          <div aria-live="polite">
            <h3>{heading}</h3>
            <Text type="secondary">{t('aboutSettings.currentVersion')} · {currentVersion || '—'}</Text>
            {isUpdating && selfUpdateStatus?.message && <p>{selfUpdateStatus.message}</p>}
          </div>
          <div className="update-actions">
            {available && canStartUpdate && !busy && (
              <Button type="primary" onClick={() => void handleStartUpdate(false)}>
                {t('aboutSettings.updateNow', { version: latestVersion })}
              </Button>
            )}
            {!busy && <Button loading={isLoading} onClick={() => { void checkVersion(); void checkRelease(); }}>
              {t(known ? 'aboutSettings.checkAgain' : 'aboutSettings.retryCheck')}
            </Button>}
            {known && <a href={updateInfo.releaseUrl} target="_blank" rel="noreferrer">
              {t('aboutSettings.releaseNotes')}
            </a>}
          </div>
          {isHomebrewInstall ? (
            <Space direction="vertical" size={4} className="settings-stack-full">
              <Text type="secondary">{t('aboutSettings.homebrewUpdateHint')}</Text>
              <Text type="secondary">{t('aboutSettings.homebrewUpdateDetail')}</Text>
              <Text code>brew upgrade cohesion</Text>
            </Space>
          ) : isPackageInstall ? (
            <Space direction="vertical" size={4} className="settings-stack-full">
              <Text type="secondary">{t('aboutSettings.packageUpdateHint')}</Text>
              <Text type="secondary">{t('aboutSettings.packageUpdateDetail')}</Text>
              <Text code>sudo dpkg -i ./cohesion_&lt;version&gt;_&lt;arch&gt;.deb</Text>
              <Text code>sudo rpm -Uvh ./cohesion-&lt;version&gt;-1.&lt;arch&gt;.rpm</Text>
            </Space>
          ) : isSystemdInstall ? (
            <Space direction="vertical" size={4} className="settings-stack-full">
              <Text type="secondary">{t('aboutSettings.systemdUpdateHint')}</Text>
              <Text type="secondary">{t('aboutSettings.systemdUpdateDetail')}</Text>
              <Text code>sudo ./install.sh --user &lt;service-user&gt;</Text>
            </Space>
          ) : isMacOS ? (
            <Space direction="vertical" size={4} className="settings-stack-full">
              <Text type="secondary">{t('aboutSettings.macOsDirectUpdateHint')}</Text>
              <Text type="secondary">{t('aboutSettings.macOsDirectUpdateDetail')}</Text>
              <Text code>brew install lteawoo/cohesion/cohesion</Text>
            </Space>
          ) : null}
          {sameVersion && canStartUpdate && !busy && <details>
            <summary>{t('aboutSettings.installOptions')}</summary>
            <Button onClick={() => void handleStartUpdate(true)}>{t('aboutSettings.reinstallNow')}</Button>
          </details>}
          {history && !busy && <div className="update-history">
            <span>{t(history.state === 'failed' ? 'aboutSettings.lastFailure' : 'aboutSettings.lastInstall')}</span>
            <span>{[history.targetVersion, updated && Number.isFinite(updated.getTime())
              ? updated.toLocaleString(i18n?.resolvedLanguage, { dateStyle: 'medium', timeStyle: 'short' }) : null]
              .filter(Boolean).join(' · ') || '—'}</span>
            {history.state === 'failed' && <Text type="danger">{history.error || history.message}</Text>}
          </div>}
        </div>
      </SettingGroup>

      <SettingGroup title={t('aboutSettings.cohesionCardTitle')}>
        <Space vertical size="small" className="settings-stack-full">
          <Text type="secondary">{t('aboutSettings.cohesionDescription')}</Text>
          <Descriptions
            size="small"
            layout="vertical"
            colon={false}
            column={1}
            labelStyle={{ fontWeight: 600 }}
            items={[
              {
                key: 'github-url',
                label: t('aboutSettings.githubUrlLabel'),
                children: (
                  <a href={REPO_URL} target="_blank" rel="noreferrer">
                    {REPO_URL}
                  </a>
                ),
              },
            ]}
          />
        </Space>
      </SettingGroup>
    </div>
  );
}
