import { Layout, Menu, Button, theme, Grid, Drawer } from 'antd';
import {
  UserOutlined,
  AppstoreOutlined,
  BgColorsOutlined,
  InfoCircleOutlined,
  GlobalOutlined,
  ClusterOutlined,
  FileSearchOutlined,
  ToolOutlined,
  SafetyCertificateOutlined,
  TeamOutlined,
  AuditOutlined,
  MenuOutlined,
  CloseOutlined,
} from '@ant-design/icons';
import { useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useAuth } from '@/features/auth/useAuth';
import GeneralSettings from './sections/GeneralSettings';
import AppearanceSettings from './sections/AppearanceSettings';
import FileProcessingSettings from './sections/FileProcessingSettings';
import ExternalStorageSettings from './sections/ExternalStorageSettings';
import ExternalToolsSettings from './sections/ExternalToolsSettings';
import ServerSettings from './sections/ServerSettings';
import SpaceSettings from './sections/SpaceSettings';
import AccountSettings from './sections/AccountSettings';
import PermissionSettings from './sections/PermissionSettings';
import AuditLogsSettings from './sections/AuditLogsSettings';
import ProfileSettings from './sections/ProfileSettings';
import AboutSettings from './sections/AboutSettings';
import HeaderBrand from '@/components/common/HeaderBrand';
import HeaderGroup from '@/components/common/HeaderGroup';
import SidePanelShell from '@/components/common/SidePanelShell';
import { useTranslation } from 'react-i18next';
import '@/assets/css/settings.css';

const { Sider, Content, Header } = Layout;

type SettingsSection =
  | 'profile'
  | 'general'
  | 'appearance'
  | 'processing'
  | 'external-storage'
  | 'external-tools'
  | 'server'
  | 'spaces'
  | 'permissions'
  | 'accounts'
  | 'auditLogs'
  | 'about';

const SettingsPage = () => {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const screens = Grid.useBreakpoint();
  const isMobile = !screens.lg;
  const navigate = useNavigate();
  const { user } = useAuth();
  const path = useLocation().pathname.replace(/\/$/, '');
  const routeSection = path === '/settings/processing' ? 'processing' : path === '/settings/external-tools' ? 'external-tools' : path === '/settings/external-storage' ? 'external-storage' : undefined;
  const isAdmin = user?.role === 'admin';
  const [localSection, setLocalSection] = useState<SettingsSection>('profile');
  const [isNavOpen, setIsNavOpen] = useState(false);

  const selectedSection = routeSection ?? localSection;
  useEffect(() => {
    if (routeSection && !isAdmin) navigate('/settings', { replace: true });
  }, [routeSection, isAdmin, navigate]);

  const selectSection = (section: SettingsSection) => {
    if (section === 'processing' || section === 'external-tools' || section === 'external-storage') {
      if (isAdmin && section !== routeSection) navigate('/settings/' + section);
    } else {
      setLocalSection(section);
      if (routeSection) navigate('/settings');
    }
    setIsNavOpen(false);
  };
  const permissions = user?.permissions ?? [];
  const canAccessServerSettings = permissions.includes('server.config.read');
  const canAccessSpaceSettings = permissions.includes('space.read');
  const canAccessAccountSettings = permissions.includes('account.read');
  const canAccessAuditLogs = permissions.includes('account.read');

  const menuItems = useMemo(() => [
    {
      key: 'profile',
      icon: <UserOutlined />,
      label: t('settingsPage.sections.profile'),
    },
    {
      key: 'general',
      icon: <AppstoreOutlined />,
      label: t('settingsPage.sections.general'),
    },
    {
      key: 'appearance',
      icon: <BgColorsOutlined />,
      label: t('settingsPage.sections.appearance'),
    },
    ...(canAccessServerSettings ? [{
      key: 'server',
      icon: <GlobalOutlined />,
      label: t('settingsPage.sections.server'),
    }] : []),
    ...(isAdmin ? [{
      key: 'processing',
      icon: <FileSearchOutlined />,
      label: t('settingsPage.sections.processing'),
    }, {
      key: 'external-storage', icon: <ClusterOutlined />, label: t('externalStorage.title'),
    }, {
      key: 'external-tools', icon: <ToolOutlined />, label: t('settingsPage.sections.externalTools'),
    }] : []),
    ...(canAccessSpaceSettings ? [{
      key: 'spaces',
      icon: <ClusterOutlined />,
      label: t('settingsPage.sections.spaces'),
    }] : []),
    ...(canAccessAccountSettings ? [{
      key: 'permissions',
      icon: <SafetyCertificateOutlined />,
      label: t('settingsPage.sections.permissions'),
    }] : []),
    ...(canAccessAccountSettings ? [{
      key: 'accounts',
      icon: <TeamOutlined />,
      label: t('settingsPage.sections.accounts'),
    }] : []),
    ...(canAccessAuditLogs ? [{
      key: 'auditLogs',
      icon: <AuditOutlined />,
      label: t('settingsPage.sections.auditLogs'),
    }] : []),
    {
      key: 'about',
      icon: <InfoCircleOutlined />,
      label: t('settingsPage.sections.about'),
    },
  ], [isAdmin, canAccessAccountSettings, canAccessAuditLogs, canAccessServerSettings, canAccessSpaceSettings, t]);

  const effectiveSection: SettingsSection = (
    (routeSection && !isAdmin) ||
    (selectedSection === 'server' && !canAccessServerSettings) ||
    (selectedSection === 'spaces' && !canAccessSpaceSettings) ||
    (selectedSection === 'permissions' && !canAccessAccountSettings) ||
    (selectedSection === 'accounts' && !canAccessAccountSettings) ||
    (selectedSection === 'auditLogs' && !canAccessAuditLogs)
  )
    ? 'profile'
    : selectedSection;

  const renderContent = () => {
    switch (effectiveSection) {
      case 'profile':
        return <ProfileSettings />;
      case 'general':
        return <GeneralSettings />;
      case 'appearance':
        return <AppearanceSettings />;
      case 'external-storage':
        return <ExternalStorageSettings key={user?.id} />;
      case 'external-tools':
        return <ExternalToolsSettings key={user?.id} />;
      case 'processing':
        return <FileProcessingSettings />;
      case 'server':
        return canAccessServerSettings ? <ServerSettings /> : <ProfileSettings />;
      case 'spaces':
        return canAccessSpaceSettings ? <SpaceSettings /> : <ProfileSettings />;
      case 'permissions':
        return canAccessAccountSettings ? <PermissionSettings /> : <ProfileSettings />;
      case 'accounts':
        return canAccessAccountSettings ? <AccountSettings /> : <ProfileSettings />;
      case 'auditLogs':
        return canAccessAuditLogs ? <AuditLogsSettings /> : <ProfileSettings />;
      case 'about':
        return <AboutSettings />;
      default:
        return <ProfileSettings />;
    }
  };

  return (
    <Layout className="layout-page">
      <Header
        className="layout-header"
        style={{
          background: token.colorBgContainer,
        }}
      >
        <HeaderGroup align="start">
          {isMobile && (
            <Button
              type="text"
              icon={<MenuOutlined />}
              onClick={() => setIsNavOpen(true)}
              aria-label={t('settingsPage.openMenu')}
              aria-expanded={isNavOpen}
              title={t('settingsPage.menuTitle')}
            />
          )}
          <HeaderBrand
            text="Cohesion"
            color={token.colorText}
            onClick={() => navigate('/')}
            ariaLabel={t('mainLayout.goHome')}
            title={t('mainLayout.goHome')}
          />
        </HeaderGroup>
      </Header>

      <Layout className="layout-body">
        {!isMobile && (
          <Sider
            className="layout-sider settings-sider"
            width={224}
            style={{
              background: token.colorBgContainer,
            }}
          >
            <SidePanelShell title={t('settingsPage.sideTitle')}>
              <Menu
                aria-label={t('settingsPage.sideTitle')}
                className="settings-nav-menu"
                mode="inline"
                selectedKeys={[effectiveSection]}
                items={menuItems}
                onClick={({ key }: { key: string }) => selectSection(key as SettingsSection)}
              />
            </SidePanelShell>
          </Sider>
        )}

        <Content
          key={effectiveSection}
          className="layout-content-scroll settings-content"
          style={{
            background: token.colorBgContainer,
          }}
        >
          {renderContent()}
        </Content>

        <Drawer
          rootClassName="app-drawer app-drawer--no-header app-drawer--nav app-drawer--settings-nav"
          title={t('settingsPage.sideTitle')}
          placement="left"
          open={isMobile && isNavOpen}
          onClose={() => setIsNavOpen(false)}
          maskClosable
        >
          <div
            className="layout-sider layout-sider-panel"
            style={{
              height: '100%',
              width: '100%',
              background: token.colorBgContainer,
            }}
          >
            <SidePanelShell
              title={t('settingsPage.sideTitle')}
              leftAction={(
                <Button
                  className="panel-close-btn"
                  type="text"
                  icon={<CloseOutlined />}
                  size="small"
                  onClick={() => setIsNavOpen(false)}
                  aria-label={t('settingsPage.closeMenu')}
                  title={t('settingsPage.closeMenu')}
                />
              )}
            >
              <Menu
                aria-label={t('settingsPage.sideTitle')}
                className="settings-nav-menu"
                mode="inline"
                selectedKeys={[effectiveSection]}
                items={menuItems}
                onClick={({ key }: { key: string }) => selectSection(key as SettingsSection)}
              />
            </SidePanelShell>
          </div>
        </Drawer>
      </Layout>
    </Layout>
  );
};

export default SettingsPage;
