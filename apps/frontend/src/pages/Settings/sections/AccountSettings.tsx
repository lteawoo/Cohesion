import { useCallback, useEffect, useState } from 'react';
import { App, Button, Input, Modal, Popconfirm, Select, Space, Typography } from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined, ReloadOutlined, UserOutlined } from '@ant-design/icons';
import SettingsDetail from '../components/SettingsDetail';
import type { ChangeEvent } from 'react';
import {
  type AccountRole,
  type AccountUser,
  type SpacePermission,
  type UserSpacePermission,
  createAccount,
  deleteAccount,
  listAccountPermissions,
  listAccounts,
  listSpaces,
  updateAccountPermissions,
  updateAccount,
} from '@/api/accounts';
import { ApiError } from '@/api/error';
import { useAuth } from '@/features/auth/useAuth';
import { listRoles } from '@/api/roles';
import SettingSectionHeader from '../components/SettingSectionHeader';
import { useTranslation } from 'react-i18next';

const { Text } = Typography;

interface CreateAccountForm {
  username: string;
  password: string;
  nickname: string;
  role: AccountRole;
}

interface EditAccountForm {
  nickname: string;
  password: string;
  role: AccountRole;
}

const defaultCreateForm: CreateAccountForm = {
  username: '',
  password: '',
  nickname: '',
  role: 'user',
};

const AccountSettings = () => {
  const { t, i18n } = useTranslation();
  const { user } = useAuth();
  const canWrite = user?.permissions.includes('account.write') ?? false;
  const canReadSpaces = user?.permissions?.includes('space.read') ?? false;
  const [query, setQuery] = useState('');
  const [selectedId, setSelectedId] = useState<number>();
  const [detailOpen, setDetailOpen] = useState(false);
  const { message } = App.useApp();
  const [users, setUsers] = useState<AccountUser[]>([]);
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [updatingId, setUpdatingId] = useState<number | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [isCreateModalOpen, setIsCreateModalOpen] = useState(false);
  const [createForm, setCreateForm] = useState<CreateAccountForm>(defaultCreateForm);
  const [editTarget, setEditTarget] = useState<AccountUser | null>(null);
  const [editForm, setEditForm] = useState<EditAccountForm>({
    nickname: '',
    password: '',
    role: 'user',
  });
  const [permissionTarget, setPermissionTarget] = useState<AccountUser | null>(null);
  const [spaceList, setSpaceList] = useState<{ id: number; name: string; external?: boolean }[]>([]);
  const [spacePermissionMap, setSpacePermissionMap] = useState<Record<number, SpacePermission | undefined>>({});
  const [permissionLoading, setPermissionLoading] = useState(false);
  const [permissionSaving, setPermissionSaving] = useState(false);
  const [roleNames, setRoleNames] = useState<AccountRole[]>(['admin', 'user']);
  const roleLabel = (name: AccountRole) => {
    if (name === 'admin') return t('profileSettings.roleAdmin');
    if (name === 'user') return t('profileSettings.roleUser');
    return name;
  };
  const roleOptions = roleNames.map(value => ({ value, label: roleLabel(value) }));

  const loadUsers = useCallback(async () => {
    setLoading(true);
    try {
      const data = await listAccounts();
      setUsers(data);
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('accountSettings.loadAccountsFailed'));
    } finally {
      setLoading(false);
    }
  }, [message, t]);

  useEffect(() => {
    void loadUsers();
  }, [loadUsers]);

  const loadRoles = useCallback(async () => {
    try {
      const roles = await listRoles();
      setRoleNames(roles.map(role => role.name));
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('accountSettings.loadRolesFailed'));
    }
  }, [message, t]);

  useEffect(() => {
    void loadRoles();
  }, [loadRoles]);

  const validateCreate = (): boolean => {
    if (createForm.username.trim().length < 3) {
      message.error(t('accountSettings.usernameMinLength'));
      return false;
    }
    if (createForm.password.trim().length < 6) {
      message.error(t('accountSettings.passwordMinLength'));
      return false;
    }
    if (createForm.nickname.trim().length === 0) {
      message.error(t('accountSettings.nicknameRequired'));
      return false;
    }
    return true;
  };

  const handleCreate = async () => {
    if (!validateCreate()) {
      return;
    }

    setCreating(true);
    try {
      await createAccount({
        username: createForm.username.trim(),
        password: createForm.password,
        nickname: createForm.nickname.trim(),
        role: createForm.role,
      });
      message.success(t('accountSettings.createSuccess'));
      setIsCreateModalOpen(false);
      setCreateForm(defaultCreateForm);
      await loadUsers();
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('accountSettings.createFailed'));
    } finally {
      setCreating(false);
    }
  };

  const handleOpenEdit = (user: AccountUser) => {
    setEditTarget(user);
    setEditForm({
      nickname: user.nickname,
      password: '',
      role: user.role,
    });
  };

  const validateEdit = (): boolean => {
    if (editForm.nickname.trim().length === 0) {
      message.error(t('accountSettings.nicknameRequired'));
      return false;
    }
    if (editForm.password.trim().length > 0 && editForm.password.trim().length < 6) {
      message.error(t('accountSettings.passwordMinLength'));
      return false;
    }
    return true;
  };

  const handleEdit = async () => {
    if (!editTarget || !validateEdit()) {
      return;
    }

    setUpdatingId(editTarget.id);
    try {
      await updateAccount(editTarget.id, {
        nickname: editForm.nickname.trim(),
        role: editForm.role,
        ...(editForm.password.trim().length > 0 ? { password: editForm.password } : {}),
      });
      message.success(t('accountSettings.editSuccess'));
      setEditTarget(null);
      await loadUsers();
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('accountSettings.editFailed'));
    } finally {
      setUpdatingId(null);
    }
  };

  const handleDelete = async (user: AccountUser) => {
    setDeletingId(user.id);
    try {
      await deleteAccount(user.id);
      message.success(t('accountSettings.deleteSuccess'));
      await loadUsers();
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('accountSettings.deleteFailed'));
    } finally {
      setDeletingId(null);
    }
  };

  const loadAccountPermissions = useCallback(async (account: AccountUser) => {
    setPermissionLoading(true);
    try {
      const [spaces, permissions] = await Promise.all([
        canReadSpaces ? listSpaces() : undefined,
        listAccountPermissions(account.id),
      ]);

      const permissionMap: Record<number, SpacePermission | undefined> = {};
      permissions.forEach((item) => {
        permissionMap[item.spaceId] = item.permission;
      });

      setSpaceList(spaces?.map((space) => ({ id: space.id, name: space.space_name, external: !!space.source_kind }))
        ?? permissions.map(({ spaceId: id }) => ({ id, name: t('accountSettings.spaceId', { id }) })));
      setSpacePermissionMap(permissionMap);
      setPermissionTarget(account);
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('accountSettings.loadSpacePermissionsFailed'));
    } finally {
      setPermissionLoading(false);
    }
  }, [canReadSpaces, message, t]);

  const handleSavePermissions = async () => {
    if (!permissionTarget) return;
    setPermissionSaving(true);
    try {
      const payload: UserSpacePermission[] = Object.entries(spacePermissionMap)
        .filter(([, permission]) => Boolean(permission))
        .map(([spaceId, permission]) => ({
          userId: permissionTarget.id,
          spaceId: Number(spaceId),
          permission: permission as SpacePermission,
        }));

      await updateAccountPermissions(permissionTarget.id, payload);
      message.success(t('accountSettings.saveSpacePermissionsSuccess'));
      setPermissionTarget(null);
      setSpacePermissionMap({});
      setSpaceList([]);
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('accountSettings.saveSpacePermissionsFailed'));
    } finally {
      setPermissionSaving(false);
    }
  };

  const term = query.trim().toLowerCase();
  const filtered = users.filter(item => [item.nickname ?? '', item.username].some(field => field.toLowerCase().includes(term)));
  const record = filtered.find(item => item.id === selectedId) ?? filtered[0];
  const accountActions = record && (
    <Space key={record.id} size="small" wrap>
      <Button
        onClick={() => void loadAccountPermissions(record)}
      >
        {t('accountSettings.spacePermissionsButton')}
      </Button>
      <Button
        disabled={!canWrite}
        icon={<EditOutlined />}
        onClick={() => handleOpenEdit(record)}
      >
        {t('accountSettings.edit')}
      </Button>
      <Popconfirm
        title={t('accountSettings.deleteAccountTitle')}
        description={t('accountSettings.deleteAccountDescription', { username: record.username })}
        okText={t('accountSettings.delete')}
        cancelText={t('accountSettings.cancel')}
        disabled={!canWrite}
        onConfirm={() => void handleDelete(record)}
      >
        <Button
          disabled={!canWrite}
          danger
          icon={<DeleteOutlined />}
          loading={deletingId === record.id}
        >
          {t('accountSettings.delete')}
        </Button>
      </Popconfirm>
    </Space>
  );

  return (
    <div className="settings-section">
      <div className="settings-toolbar">
        <SettingSectionHeader title={t('accountSettings.sectionTitle')} subtitle={t('accountSettings.sectionSubtitle')} />
        <Button type="primary" icon={<PlusOutlined />} disabled={!canWrite} onClick={() => setIsCreateModalOpen(true)}>
          {t('accountSettings.addAccount')}
        </Button>
      </div>

      <div className="settings-split">
        <section className="settings-card" aria-busy={loading}>
          <div className="settings-toolbar">
            <h2>{t('settingsPage.allAccounts')} <small>{filtered.length}</small></h2>
            <div className="account-filter">
              <Input value={query} allowClear aria-label={t('settingsPage.searchAccounts')} placeholder={t('settingsPage.searchAccounts')}
                onChange={(event: ChangeEvent<HTMLInputElement>) => setQuery(event.target.value)} />
              <Button icon={<ReloadOutlined />} loading={loading} title={t('accountSettings.refresh')}
                aria-label={t('accountSettings.refresh')} onClick={() => void loadUsers()} />
            </div>
          </div>
          <div className="account-row account-caption" aria-hidden="true">
            <span>{t('accountSettings.columnUsername')}</span><span>{t('accountSettings.columnRole')}</span>
            <span className="account-date">{t('settingsPage.created')}</span>
          </div>
          {!filtered.length && <p role="status">{t(loading ? 'accountSettings.loading' : term ? 'settingsPage.noResults' : 'accountSettings.emptyAccounts')}</p>}
          {filtered.map(item => <button key={item.id} type="button" className="account-row settings-choice"
            aria-pressed={record?.id === item.id} onClick={() => { setSelectedId(item.id); setDetailOpen(true); }}>
            <span className="settings-identity">
              <span className="settings-avatar" aria-hidden="true">{Array.from(item.nickname || item.username)[0]}</span>
              <span><strong>{item.nickname || item.username}</strong>{item.nickname && <small>{item.username}</small>}</span>
            </span>
            <span>{roleLabel(item.role)}</span>
            <span className="account-date">{new Date(item.createdAt).toLocaleDateString(i18n?.resolvedLanguage)}</span>
            <span className="settings-chevron" aria-hidden="true">›</span>
          </button>)}
        </section>
        {record && <SettingsDetail title={t('settingsPage.accountDetails')} open={detailOpen && record.id === selectedId} onClose={() => setDetailOpen(false)}>
          <div className="settings-identity">
            <span className="settings-avatar" aria-hidden="true">{Array.from(record.nickname || record.username)[0]}</span>
            <div><h2>{record.nickname || record.username}</h2><small>@{record.username}</small></div>
          </div>
          <dl>
            <div><dt>{t('accountSettings.columnRole')}</dt><dd>{roleLabel(record.role)}</dd></div>
            <div><dt>{t('settingsPage.created')}</dt><dd>{new Date(record.createdAt).toLocaleDateString(i18n?.resolvedLanguage)}</dd></div>
          </dl>
          {accountActions}
        </SettingsDetail>}
      </div>

      <Modal
        title={t('accountSettings.createModalTitle')}
        open={isCreateModalOpen}
        onCancel={() => {
          setIsCreateModalOpen(false);
          setCreateForm(defaultCreateForm);
        }}
        onOk={() => void handleCreate()}
        okText={t('accountSettings.create')}
        cancelText={t('accountSettings.cancel')}
        okButtonProps={{ loading: creating }}
      >
        <Space orientation="vertical" size="small" style={{ width: '100%' }}>
          <Text strong>{t('accountSettings.fieldUsername')}</Text>
          <Input
            prefix={<UserOutlined />}
            autoComplete="username"
            value={createForm.username}
            onChange={(event: ChangeEvent<HTMLInputElement>) =>
              setCreateForm((prev) => ({ ...prev, username: event.target.value }))
            }
          />
          <Text strong>{t('accountSettings.fieldPassword')}</Text>
          <Input.Password
            autoComplete="new-password"
            value={createForm.password}
            onChange={(event: ChangeEvent<HTMLInputElement>) =>
              setCreateForm((prev) => ({ ...prev, password: event.target.value }))
            }
          />
          <Text strong>{t('accountSettings.fieldNickname')}</Text>
          <Input
            value={createForm.nickname}
            onChange={(event: ChangeEvent<HTMLInputElement>) =>
              setCreateForm((prev) => ({ ...prev, nickname: event.target.value }))
            }
          />
          <Text strong>{t('accountSettings.fieldRole')}</Text>
          <Select
            options={roleOptions}
            value={createForm.role}
            onChange={(value: AccountRole) => setCreateForm((prev) => ({ ...prev, role: value }))}
          />
        </Space>
      </Modal>

      <Modal
        title={t('accountSettings.editModalTitle')}
        open={Boolean(editTarget)}
        onCancel={() => {
          setEditTarget(null);
          setEditForm({ nickname: '', password: '', role: 'user' });
        }}
        onOk={() => void handleEdit()}
        okText={t('accountSettings.save')}
        cancelText={t('accountSettings.cancel')}
        okButtonProps={{ loading: updatingId !== null }}
      >
        <Space orientation="vertical" size="small" style={{ width: '100%' }}>
          <Text strong>{t('accountSettings.fieldUsername')}</Text>
          <Input value={editTarget?.username} disabled />
          <Text strong>{t('accountSettings.fieldNickname')}</Text>
          <Input
            value={editForm.nickname}
            onChange={(event: ChangeEvent<HTMLInputElement>) =>
              setEditForm((prev) => ({ ...prev, nickname: event.target.value }))
            }
          />
          <Text strong>{t('accountSettings.fieldPasswordOptional')}</Text>
          <Input.Password
            placeholder={t('accountSettings.passwordOptionalPlaceholder')}
            autoComplete="new-password"
            value={editForm.password}
            onChange={(event: ChangeEvent<HTMLInputElement>) =>
              setEditForm((prev) => ({ ...prev, password: event.target.value }))
            }
          />
          <Text strong>{t('accountSettings.fieldRole')}</Text>
          <Select
            options={roleOptions}
            value={editForm.role}
            onChange={(value: AccountRole) => setEditForm((prev) => ({ ...prev, role: value }))}
          />
        </Space>
      </Modal>

      <Modal
        title={permissionTarget
          ? t('accountSettings.spacePermissionsModalTitleWithUser', { username: permissionTarget.username })
          : t('accountSettings.spacePermissionsModalTitle')}
        open={Boolean(permissionTarget)}
        onCancel={() => {
          setPermissionTarget(null);
          setSpacePermissionMap({});
          setSpaceList([]);
        }}
        onOk={() => void handleSavePermissions()}
        okText={t('accountSettings.save')}
        cancelText={t('accountSettings.cancel')}
        okButtonProps={{ disabled: !canWrite }}
        confirmLoading={permissionSaving}
      >
        <Space orientation="vertical" size="small" className="settings-stack-full">
          {permissionLoading ? (
            <Text type="secondary">{t('accountSettings.loading')}</Text>
          ) : spaceList.length === 0 ? (
            <Text type="secondary">{t('accountSettings.noSpacePermissions')}</Text>
          ) : (
            spaceList.map((space) => (
                <div key={space.id} style={{ display: 'flex', gap: 8, alignItems: 'center', justifyContent: 'space-between' }}>
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <Text strong>{space.name}</Text>
                    {permissionTarget?.role === 'admin' && <div>{t('spaceSettings.adminAccess')}</div>}
                    {space.external && <div>{t('spaceSettings.externalReadOnly')}</div>}
                  </div>
                  <Select
                  aria-label={space.name + ' · ' + t('spaceSettings.memberColumnPermission')}
                  style={{ width: 154 }}
                  disabled={!canWrite}
                  value={spacePermissionMap[space.id] ?? 'none'}
                  options={[
                    { value: 'none', label: t('accountSettings.permissionNone') },
                    { value: 'read', label: t('accountSettings.permissionRead') },
                    { value: 'write', label: t('accountSettings.permissionWrite') },
                    { value: 'manage', label: t('accountSettings.permissionManage') },
                  ]}
                  onChange={(value: string) => {
                    setSpacePermissionMap((prev) => ({
                      ...prev,
                      [space.id]: value === 'none' ? undefined : value as SpacePermission,
                    }));
                  }}
                />
              </div>
            ))
          )}
        </Space>
      </Modal>
    </div>
  );
};

export default AccountSettings;
