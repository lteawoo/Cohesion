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
import { useTranslation } from 'react-i18next';

const { Text } = Typography;

const PermissionSettings = () => {
  const { t } = useTranslation();
  const { message } = App.useApp();
  const { user, refreshSession } = useAuth();
  const canWrite = user?.permissions.includes('account.write') ?? false;
  const [roles, setRoles] = useState<RoleItem[]>([]);
  const [permissions, setPermissions] = useState<PermissionItem[]>([]);
  const [selectedRole, setSelectedRole] = useState<string>('');
  const [selectedPermissionKeys, setSelectedPermissionKeys] = useState<string[]>([]);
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

  const roleOptions = useMemo(
    () => roles.map((role) => ({
      value: role.name,
      label: role.name,
    })),
    [roles]
  );

  const loadData = useCallback(async () => {
    setLoading(true);
    try {
      const [roleList, permissionList] = await Promise.all([
        listRoles(),
        listPermissionDefinitions(),
      ]);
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

  useEffect(() => {
    if (!selectedRoleInfo) {
      setSelectedPermissionKeys([]);
      return;
    }
    setSelectedPermissionKeys(selectedRoleInfo.permissions);
  }, [selectedRoleInfo]);

  const handleCreateRole = async () => {
    if (newRoleName.trim().length < 2) {
      message.error(t('permissionSettings.roleNameMin'));
      return;
    }

    setCreating(true);
    try {
      const created = await createRole(newRoleName.trim(), newRoleDescription.trim());
      setRoles((prev) => [...prev, { ...created, permissions: [] }].sort((a, b) => a.name.localeCompare(b.name)));
      setSelectedRole(created.name);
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
    if (!selectedRoleInfo) {
      return;
    }
    setDeleting(true);
    try {
      await deleteRole(selectedRoleInfo.name);
      const nextRoles = roles.filter((role) => role.name !== selectedRoleInfo.name);
      setRoles(nextRoles);
      setSelectedRole(nextRoles[0]?.name ?? '');
      message.success(t('permissionSettings.roleDeleteSuccess'));
    } catch (error) {
      message.error(error instanceof ApiError ? error.message : t('permissionSettings.roleDeleteFailed'));
    } finally {
      setDeleting(false);
    }
  };

  const handleSavePermissions = async () => {
    if (!selectedRoleInfo) {
      return;
    }
    setSaving(true);
    try {
      await updateRolePermissions(selectedRoleInfo.name, selectedPermissionKeys);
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
    <div className="settings-section settings-section--compact">
      <SettingSectionHeader title={t('permissionSettings.sectionTitle')} subtitle={t('permissionSettings.sectionSubtitle')} />

      <Spin spinning={loading}>
        <Space orientation="vertical" size="middle" className="settings-stack-full">
          <Space size="small" wrap>
            <Select
              value={selectedRole || undefined}
              options={roleOptions}
              onChange={(value: string) => setSelectedRole(value)}
              className="settings-input-compact"
              aria-label={t('permissionSettings.selectRolePlaceholder')}
              placeholder={t('permissionSettings.selectRolePlaceholder')}
            />
            <Button
              type="primary"
              icon={<SaveOutlined />}
              onClick={() => void handleSavePermissions()}
              loading={saving}
              disabled={!canWrite || !selectedRole}
            >
              {t('permissionSettings.savePermissionsButton')}
            </Button>
            <Popconfirm
              title={t('permissionSettings.deleteRoleTitle')}
              description={t('permissionSettings.deleteRoleDescription', { role: selectedRole || '' })}
              okText={t('permissionSettings.delete')}
              cancelText={t('permissionSettings.cancel')}
              onConfirm={() => void handleDeleteRole()}
              disabled={!canWrite || !selectedRoleInfo || selectedRoleInfo.isSystem}
            >
              <Button
                danger
                icon={<DeleteOutlined />}
                disabled={!canWrite || !selectedRoleInfo || selectedRoleInfo.isSystem}
                loading={deleting}
              >
                {t('permissionSettings.deleteRoleButton')}
              </Button>
            </Popconfirm>
          </Space>

          {selectedRoleInfo && (
            <Space vertical size={4}>
              <Text type="secondary">
                {selectedRoleInfo.isSystem
                  ? t('permissionSettings.systemRoleDescription')
                  : (selectedRoleInfo.description || t('permissionSettings.noDescription'))}
              </Text>
            </Space>
          )}

          <Checkbox.Group
            disabled={!canWrite}
            value={selectedPermissionKeys}
            onChange={(values) => setSelectedPermissionKeys(values as string[])}
            className="settings-permission-list"
          >
            {permissions.map((permission) => (
              <Checkbox key={permission.key} value={permission.key}>
                <span className="settings-permission-label">
                  <Text>{permission.description}</Text>
                  <Text type="secondary" code>{permission.key}</Text>
                </span>
              </Checkbox>
            ))}
          </Checkbox.Group>
        </Space>
      </Spin>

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
            onClick={() => void handleCreateRole()}
            loading={creating}
          >
            {t('permissionSettings.addRoleButton')}
          </Button>
        </Space>
      </SettingGroup>}
    </div>
  );
};

export default PermissionSettings;
