import { useAuth } from '@/features/auth/useAuth';
import { App, Button, Space, Typography } from 'antd';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { SiGithub } from 'react-icons/si';
import taeuLogo from '@/assets/taeu.svg';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingGroup from '../components/SettingGroup';
import SettingRow from '../components/SettingRow';
import { useUpdateCheck } from '@/features/status/hooks/useUpdateCheck';
import { useSystemVersion } from '@/features/status/hooks/useSystemVersion';
import { useSelfUpdate } from '@/features/status/hooks/useSelfUpdate';

const { Text } = Typography;
const REPO_URL = 'https://github.com/lteawoo/Cohesion';

function AboutLink({ href, children }: { href: string; children: string }) {
  return (
    <a href={href} target="_blank" rel="noreferrer">
      {children}<span aria-hidden="true"> ↗</span>
    </a>
  );
}

export default function AboutSettings() {
  const { t, i18n } = useTranslation();
  const githubLabel = t('aboutSettings.github');
  const taeuLabel = t('aboutSettings.taeu');
  const site = i18n?.resolvedLanguage?.split('-')[0] === 'ko'
    ? 'https://cohesion.taeu.dev/ko/'
    : 'https://cohesion.taeu.dev/';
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
  const versionStatus = busy ? t('aboutSettings.updateInProgress')
    : !known ? t(isLoading ? 'aboutSettings.checking' : 'aboutSettings.checkFailed')
    : sameVersion ? t('aboutSettings.currentTitle')
    : null;
  const isHomebrewInstall = installChannel === 'homebrew';
  const isPackageInstall = installChannel === 'package';
  const isSystemdInstall = installChannel === 'systemd';
  const isDockerInstall = installChannel === 'docker';
  const isMacOS = runtimeOs === 'darwin';
  const canStartUpdate =
    canWrite && !!versionInfo?.os && !!currentVersion && currentVersion !== 'dev' && !isMacOS &&
    !isHomebrewInstall && !isPackageInstall && !isSystemdInstall && !isDockerInstall;


  const handleStartUpdate = async (force: boolean) => {
    try {
      await startUpdate(force);
      message.info(force ? t('aboutSettings.reinstallStartHint') : t('aboutSettings.updateStartHint'));
    } catch (error) {
      message.error((error as Error).message || t('aboutSettings.updateFailed'));
    }
  };

  return (
    <div className="settings-section">
      <SettingSectionHeader title={t('aboutSettings.sectionTitle')} />

      <div className="settings-split about-layout">
        <SettingGroup
          title={t('aboutSettings.cardTitle')}
          action={!busy && (
            <Button loading={isLoading} onClick={() => { void checkVersion(); void checkRelease(); }}>
              {t(known || isLoading ? 'aboutSettings.checkAgain' : 'aboutSettings.retryCheck')}
            </Button>
          )}
        >
          <div className="settings-row-list">
            <SettingRow left={t('aboutSettings.currentVersion')} right={currentVersion || '—'} />
            <SettingRow
              left={t('aboutSettings.latestVersion')}
              right={(
                <Space size={8} wrap>
                  <div className="settings-label-stack" aria-live="polite">
                    {known && <span>{latestVersion}</span>}
                    {versionStatus && <Text type="secondary">{versionStatus}</Text>}
                    {isUpdating && selfUpdateStatus?.message && <Text type="secondary">{selfUpdateStatus.message}</Text>}
                  </div>
                  {known && <a href={updateInfo.releaseUrl} target="_blank" rel="noreferrer">
                    {t('aboutSettings.releaseNotes')}
                  </a>}
                  {available && canStartUpdate && !busy && (
                    <Button
                      type="primary"
                      aria-label={t('aboutSettings.updateNow', { version: latestVersion })}
                      onClick={() => void handleStartUpdate(false)}
                    >
                      {t('aboutSettings.install')}
                    </Button>
                  )}
                </Space>
              )}
            />
            {history && !busy && (
              <SettingRow
                left={t(history.state === 'failed' ? 'aboutSettings.lastFailure' : 'aboutSettings.lastInstall')}
                right={(
                  <div className="settings-label-stack">
                    <Text type="secondary">{[history.targetVersion, updated && Number.isFinite(updated.getTime())
                      ? updated.toLocaleString(i18n?.resolvedLanguage, { dateStyle: 'medium', timeStyle: 'short' }) : null]
                      .filter(Boolean).join(' · ') || '—'}</Text>
                    {history.state === 'failed' && <Text type="danger">{history.error || history.message}</Text>}
                  </div>
                )}
              />
            )}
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
          ) : isDockerInstall ? (
            <Space direction="vertical" size={4} className="settings-stack-full">
              <Text type="secondary">{t('aboutSettings.dockerUpdateHint')}</Text>
              <Text code>docker compose up -d --build</Text>
            </Space>
          ) : isMacOS ? (
            <Space direction="vertical" size={4} className="settings-stack-full">
              <Text type="secondary">{t('aboutSettings.macOsDirectUpdateHint')}</Text>
              <Text type="secondary">{t('aboutSettings.macOsDirectUpdateDetail')}</Text>
              <Text code>brew install lteawoo/cohesion/cohesion</Text>
            </Space>
          ) : null}
          {sameVersion && canStartUpdate && !busy && <details className="settings-disclosure">
            <summary>{t('aboutSettings.installOptions')}</summary>
            <Button onClick={() => void handleStartUpdate(true)}>{t('aboutSettings.reinstallNow')}</Button>
          </details>}
        </SettingGroup>

        <SettingGroup title={t('aboutSettings.cohesionCardTitle')}>
          <Space vertical size="small" className="settings-stack-full">
            <Text type="secondary">{t('aboutSettings.cohesionDescription')}</Text>
            <div className="about-links">
              <AboutLink href={site}>{t('aboutSettings.website')}</AboutLink>
              <AboutLink href={`${site}docs/getting-started/`}>{t('aboutSettings.userGuide')}</AboutLink>
              <AboutLink href={`${site}changelog/`}>{t('aboutSettings.changelog')}</AboutLink>
              <AboutLink href={`${REPO_URL}/issues`}>{t('aboutSettings.reportIssue')}</AboutLink>
            </div>
            <div className="about-icons">
              <a href={REPO_URL} target="_blank" rel="noreferrer" title={githubLabel} aria-label={githubLabel}>
                <SiGithub size={20} aria-hidden="true" />
              </a>
              <a href="https://taeu.dev" target="_blank" rel="noreferrer" title={taeuLabel} aria-label={taeuLabel}>
                <img src={taeuLogo} width={20} height={20} alt="" />
              </a>
            </div>
          </Space>
        </SettingGroup>
      </div>
    </div>
  );
}
