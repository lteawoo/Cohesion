import { useAuth } from '@/features/auth/useAuth';
import { App, Button, Descriptions, Space, Typography } from 'antd';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingGroup from '../components/SettingGroup';
import { useUpdateCheck } from '@/features/status/hooks/useUpdateCheck';
import { useSystemVersion } from '@/features/status/hooks/useSystemVersion';
import { useSelfUpdate } from '@/features/status/hooks/useSelfUpdate';

const { Text } = Typography;
const REPO_URL = 'https://github.com/lteawoo/Cohesion';

export default function AboutSettings() {
  const { t } = useTranslation();
  const { message } = App.useApp();
  const { updateInfo } = useUpdateCheck();
  const { versionInfo } = useSystemVersion();
  const { user } = useAuth();
  const canRead = user?.permissions.includes('server.config.read') ?? false;
  const canWrite = user?.permissions.includes('server.config.write') ?? false;
  const { status: selfUpdateStatus, isStarting, isUpdating, startUpdate } = useSelfUpdate(canRead);
  const runtimeOs = versionInfo?.os ?? '';
  const installChannel = versionInfo?.installChannel ?? 'direct';

  const currentVersion = useMemo(() => {
    if (updateInfo?.currentVersion) {
      return updateInfo.currentVersion;
    }
    if (versionInfo?.version) {
      return versionInfo.version;
    }
    return 'dev';
  }, [updateInfo?.currentVersion, versionInfo?.version]);

  const latestVersion = updateInfo?.latestVersion ?? '-';
  const isHomebrewInstall = installChannel === 'homebrew';
  const isPackageInstall = installChannel === 'package';
  const isSystemdInstall = installChannel === 'systemd';
  const isMacOS = runtimeOs === 'darwin';
  const canStartUpdate =
    canWrite && currentVersion !== 'dev' && !isMacOS && !isHomebrewInstall && !isPackageInstall && !isSystemdInstall;
  const isForceUpdate = canStartUpdate && updateInfo !== null && !updateInfo.updateAvailable;

  const handleStartUpdate = async () => {
    try {
      await startUpdate(isForceUpdate);
      message.info(isForceUpdate ? t('aboutSettings.reinstallStartHint') : t('aboutSettings.updateStartHint'));
    } catch (error) {
      message.error((error as Error).message || t('aboutSettings.updateFailed'));
    }
  };

  return (
    <div className="settings-section settings-section--compact">
      <SettingSectionHeader title={t('aboutSettings.sectionTitle')} />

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

      <SettingGroup title={t('aboutSettings.cardTitle')}>
        <Space vertical size="small" className="settings-stack-full">
          <Descriptions
            size="small"
            layout="vertical"
            colon={false}
            column={1}
            labelStyle={{ fontWeight: 600 }}
            items={[
              {
                key: 'current-version',
                label: t('aboutSettings.currentVersion'),
                children: <Text code>{currentVersion}</Text>,
              },
              {
                key: 'latest-version',
                label: t('aboutSettings.latestVersion'),
                children: <Text code>{latestVersion}</Text>,
              },
            ]}
          />
          {selfUpdateStatus?.message && (
            <Text type={selfUpdateStatus.state === 'failed' ? 'danger' : 'secondary'}>
              {selfUpdateStatus.message}
            </Text>
          )}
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
          ) : (
            <Button
              type="primary"
              disabled={!canStartUpdate}
              loading={isStarting || isUpdating}
              onClick={handleStartUpdate}
            >
              {isStarting || isUpdating
                ? t('aboutSettings.updateInProgress')
                : (isForceUpdate ? t('aboutSettings.reinstallNow') : t('aboutSettings.updateNow'))}
            </Button>
          )}
        </Space>
      </SettingGroup>
    </div>
  );
}
