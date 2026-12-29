import { Layout, Button, theme, Grid, Drawer } from 'antd';
import {
  UserOutlined,
  AppstoreOutlined,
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
import { useDiscardChanges } from '@/components/useDiscardChanges';
import { useTranslation } from 'react-i18next';
import '@/assets/css/settings.css';
import './layout.css';

const { Sider, Content, Header } = Layout;

type SettingsSection =
  | 'profile'
  | 'general'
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
  const location = useLocation();
  const path = location.pathname.replace(/\/$/, '');
  const spaceId = new URLSearchParams(location.search).get('spaceId');
  const [isNavOpen, setIsNavOpen] = useState(false);
  const [dirty, setDirty] = useState(false);
  const confirmLeave = useDiscardChanges(dirty);
  const isAdmin = user?.role === 'admin';
  const selectSection = (section: string) => {
    if (section === effectiveSection) {
      setIsNavOpen(false);
      return;
    }
    confirmLeave(() => {
      navigate(section === 'profile' ? '/settings' : '/settings/' + section);
      setIsNavOpen(false);
    });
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

  const requested = path === '/settings' ? 'profile' : path.split('/').pop();
  const active = menuItems.find(item => item.key === requested);
  const effectiveSection = active?.key ?? 'profile';
  useEffect(() => {
    if (!active) navigate('/settings', { replace: true });
  }, [active, navigate]);

  const groups: [string, SettingsSection[]][] = [
    ['personal', ['profile', 'general']],
    ['connections', ['server', 'processing', 'external-storage', 'external-tools']],
    ['access', ['spaces', 'accounts', 'permissions']],
    ['system', ['auditLogs', 'about']],
  ];
  const navigation = <nav className="settings-navigation" aria-label={t('settingsPage.sideTitle')}>
    {groups.map(([name, keys]) => {
      const items = keys.flatMap(key => menuItems.filter(item => item.key === key));
      if (!items.length) return null;
      return <section key={name}>
        <h2>{t('settingsPage.' + name)}</h2>
        {items.map(item => <button type="button" key={item.key}
          aria-current={effectiveSection === item.key ? 'page' : undefined}
          onClick={() => selectSection(item.key)}>{item.icon}{item.label}</button>)}
      </section>;
    })}
  </nav>;

  const renderContent = () => {
    switch (effectiveSection) {
      case 'profile':
        return <ProfileSettings />;
      case 'general':
        return <GeneralSettings />;
      case 'external-storage':
        return <ExternalStorageSettings key={user?.id} />;
      case 'external-tools':
        return <ExternalToolsSettings key={user?.id} />;
      case 'processing':
        return <FileProcessingSettings />;
      case 'server':
        return canAccessServerSettings ? <ServerSettings /> : <ProfileSettings />;
      case 'spaces':
        return canAccessSpaceSettings ? <SpaceSettings requestedId={spaceId} onDirtyChange={setDirty}
          onPick={spaceId === null ? undefined : id => navigate('/settings/spaces?spaceId=' + id, { replace: true })} />
          : <ProfileSettings />;
      case 'permissions':
        return canAccessAccountSettings ? <PermissionSettings onDirtyChange={setDirty} /> : <ProfileSettings />;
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
    <Layout className="layout-page settings-page">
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
            onClick={() => confirmLeave(() => navigate('/'))}
            ariaLabel={t('mainLayout.goHome')}
            title={t('mainLayout.goHome')}
          />
          <span className="settings-brand-label">{t('settingsPage.sideTitle')}</span>
        </HeaderGroup>
        <button className="settings-avatar" type="button" aria-label={t('settingsPage.sections.profile')}
          onClick={() => selectSection('profile')}>{Array.from(user?.nickname || user?.username || '?')[0]}</button>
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
              {navigation}
            </SidePanelShell>
          </Sider>
        )}

        <Content
          key={effectiveSection}
          className="layout-content-scroll settings-content"
          style={{
            background: token.colorBgLayout,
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
              {navigation}
            </SidePanelShell>
          </div>
        </Drawer>
      </Layout>
    </Layout>
  );
};

export default SettingsPage;
