import { useCallback, useEffect, useMemo, useState, type ChangeEvent } from 'react';
import { App, Button, Checkbox, Input, Popconfirm, Select, Space, Spin, Typography } from 'antd';
import { DeleteOutlined, PlusOutlined, SaveOutlined } from '@ant-design/icons';
import {
  createRole,
  deleteRole,
  listPermissionDefinitions,
  listRoles,
  updateRolePermissions,
  type PermissionItem,
  type RoleItem,
} from '@/api/roles';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingGroup from '../components/SettingGroup';
import { ApiError } from '@/api/error';
import { useAuth } from '@/features/auth/useAuth';
import { useDiscardChanges } from '@/components/useDiscardChanges';
import { useTranslation } from 'react-i18next';

const { Text } = Typography;

const PermissionSettings = ({ onDirtyChange }: { onDirtyChange?: (dirty: boolean) => void }) => {
  const { t } = useTranslation();
  const { message } = App.useApp();
  const { user, refreshSession } = useAuth();
  const canWrite = user?.permissions.includes('account.write') ?? false;
  const [roles, setRoles] = useState<RoleItem[]>([]);
  const [permissions, setPermissions] = useState<PermissionItem[]>([]);
  const [selectedRole, setSelectedRole] = useState<string>('');
  const [draftKeys, setDraftKeys] = useState<string[]>();
  const [newRoleName, setNewRoleName] = useState('');
  const [newRoleDescription, setNewRoleDescription] = useState('');
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const selectedRoleInfo = useMemo(
    () => roles.find((role) => role.name === selectedRole),
    [roles, selectedRole]
  );

  const [showCodes, setShowCodes] = useState(false);
  const busy = loading || saving || creating || deleting;
  const groups = new Map<string, PermissionItem[]>();
  for (const permission of permissions) {
    const prefix = permission.key.split('.')[0];
    const name = ['account', 'file', 'profile', 'server', 'space'].includes(prefix) ? prefix : 'other';
    const items = groups.get(name) ?? [];
    items.push(permission);
    groups.set(name, items);
  }

  const loadData = useCallback(async () => {
    setLoading(true);
    try {
      const [roleList, permissionList] = await Promise.all([
        listRoles(),
        listPermissionDefinitions(),
      ]);
      setDraftKeys(undefined);
      setRoles(roleList);
      setPermissions(permissionList);
      setSelectedRole((prev) => {
        if (prev && roleList.some((role) => role.name === prev)) {
          return prev;
        }
        return roleList[0]?.name ?? '';
      });
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('permissionSettings.loadFailed'));
    } finally {
      setLoading(false);
    }
  }, [message, t]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const selectedPermissionKeys = draftKeys ?? selectedRoleInfo?.permissions ?? [];
  const savedKeys = selectedRoleInfo?.permissions ?? [];
  const dirty = canWrite && (savedKeys.length !== selectedPermissionKeys.length
    || savedKeys.some(key => !selectedPermissionKeys.includes(key)));
  const confirmDiscard = useDiscardChanges(dirty, onDirtyChange);

  const selectRole = (name: string) => {
    if (name === selectedRole) return;
    setDraftKeys(undefined);
    setSelectedRole(name);
  };

  const requestRole = (name: string) => {
    if (name !== selectedRole) confirmDiscard(() => selectRole(name));
  };

  const handleCreateRole = async () => {
    if (newRoleName.trim().length < 2) {
      message.error(t('permissionSettings.roleNameMin'));
      return;
    }

    setCreating(true);
    try {
      const created = await createRole(newRoleName.trim(), newRoleDescription.trim());
      setRoles((prev) => [...prev, { ...created, permissions: [] }].sort((a, b) => a.name.localeCompare(b.name)));
      selectRole(created.name);
      setNewRoleName('');
      setNewRoleDescription('');
      message.success(t('permissionSettings.roleCreateSuccess'));
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('permissionSettings.roleCreateFailed'));
    } finally {
      setCreating(false);
    }
  };

  const handleDeleteRole = async () => {
    if (!canWrite || !selectedRoleInfo || selectedRoleInfo.isSystem) return;
    setDeleting(true);
    try {
      await deleteRole(selectedRoleInfo.name);
      const nextRoles = roles.filter((role) => role.name !== selectedRoleInfo.name);
      setRoles(nextRoles);
      selectRole(nextRoles[0]?.name ?? '');
      message.success(t('permissionSettings.roleDeleteSuccess'));
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('permissionSettings.roleDeleteFailed'));
    } finally {
      setDeleting(false);
    }
  };

  const handleSavePermissions = async () => {
    if (!dirty || !selectedRoleInfo || busy) return;
    setSaving(true);
    try {
      await updateRolePermissions(selectedRoleInfo.name, selectedPermissionKeys);
      setDraftKeys(undefined);
      setRoles((prev) => prev.map((role) => (
        role.name === selectedRoleInfo.name
          ? { ...role, permissions: selectedPermissionKeys }
          : role
      )));
      if (user?.role === selectedRoleInfo.name) {
        await refreshSession();
      }
      message.success(t('permissionSettings.savePermissionsSuccess'));
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('permissionSettings.savePermissionsFailed'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="settings-section">
      <SettingSectionHeader title={t('permissionSettings.sectionTitle')} subtitle={t('permissionSettings.sectionSubtitle')} />

      <Spin spinning={loading}>
        <div className="role-layout">
          <div className="role-sidebar">
            <SettingGroup title={t('settingsPage.admin.roles')}>
              <div className="role-list">
                {roles.map(role => <button key={role.name} type="button" className="settings-choice role-choice"
                  aria-pressed={role.name === selectedRole} disabled={busy} onClick={() => requestRole(role.name)}>
                  <strong>{role.name}</strong>
                  <small>{t('settingsPage.admin.grants', { count: role.permissions?.length ?? 0 })}</small>
                </button>)}
              </div>
              <Select className="role-picker" aria-label={t('permissionSettings.selectRolePlaceholder')}
                disabled={busy} value={selectedRole || undefined} onChange={requestRole}
                options={roles.map(role => ({ value: role.name, label: role.name }))} />
            </SettingGroup>
          </div>
          {selectedRoleInfo && <section className="settings-card role-editor">
            <div className="settings-toolbar">
              <h2>{selectedRole}</h2>
              {dirty && <Text type="warning" role="status">{t('drafts.pending')}</Text>}
              <Checkbox checked={showCodes} onChange={event => setShowCodes(event.target.checked)}>
                {t('settingsPage.admin.showCodes')}
              </Checkbox>
            </div>
            <Text type="secondary">{selectedRoleInfo.isSystem
              ? t('permissionSettings.systemRoleDescription')
              : selectedRoleInfo.description || t('permissionSettings.noDescription')}</Text>
            {Array.from(groups, ([name, items]) => (
              <fieldset key={name}>
                <legend>{t('settingsPage.admin.' + name)}</legend>
                {items.map(permission => (
                  <Checkbox key={permission.key} disabled={!canWrite || busy}
                    checked={selectedPermissionKeys.includes(permission.key)}
                    onChange={event => {
                      const checked = event.target.checked;
                      setDraftKeys(previous => {
                        const keys = previous ?? selectedRoleInfo.permissions ?? [];
                        return checked ? [...keys, permission.key] : keys.filter(key => key !== permission.key);
                      });
                    }}>
                    <span className="settings-permission-label">
                      {permission.description}
                      {showCodes && <Text type="secondary" code>{permission.key}</Text>}
                    </span>
                  </Checkbox>
                ))}
              </fieldset>
            ))}
            {canWrite && <Space wrap>
              {dirty && <Button disabled={busy} onClick={() => setDraftKeys(undefined)}>{t('drafts.reset')}</Button>}
              <Button type="primary" icon={<SaveOutlined />} disabled={busy || !dirty}
                loading={saving} onClick={() => void handleSavePermissions()}>
                {t('permissionSettings.savePermissionsButton')}
              </Button>
            </Space>}
            {canWrite && !selectedRoleInfo.isSystem && <div className="role-danger">
              <Popconfirm key={selectedRole}
                title={t('permissionSettings.deleteRoleTitle')}
                description={t('permissionSettings.deleteRoleDescription', { role: selectedRole || '' })}
                okText={t('permissionSettings.delete')}
                cancelText={t('permissionSettings.cancel')}
                onConfirm={() => void handleDeleteRole()}
                disabled={busy}
              >
                <Button
                  danger
                  icon={<DeleteOutlined />}
                  disabled={busy}
                  loading={deleting}
                >
                  {t('permissionSettings.deleteRoleButton')}
                </Button>
              </Popconfirm>
            </div>}
          </section>}
          {canWrite && <SettingGroup title={t('permissionSettings.newRoleCardTitle')}>
            <Space vertical size="small" className="settings-stack-full">
              <Input
                aria-label={t('permissionSettings.newRoleNamePlaceholder')}
                placeholder={t('permissionSettings.newRoleNamePlaceholder')}
                value={newRoleName}
                onChange={(event: ChangeEvent<HTMLInputElement>) => setNewRoleName(event.target.value)}
              />
              <Input
                aria-label={t('permissionSettings.newRoleDescriptionPlaceholder')}
                placeholder={t('permissionSettings.newRoleDescriptionPlaceholder')}
                value={newRoleDescription}
                onChange={(event: ChangeEvent<HTMLInputElement>) => setNewRoleDescription(event.target.value)}
              />
              <Button
                type="dashed"
                icon={<PlusOutlined />}
                onClick={() => confirmDiscard(() => void handleCreateRole(), dirty && newRoleName.trim().length >= 2)}
                disabled={busy}
                loading={creating}
              >
                {t('permissionSettings.addRoleButton')}
              </Button>
            </Space>
          </SettingGroup>}
        </div>
      </Spin>
    </div>
  );
};

export default PermissionSettings;
