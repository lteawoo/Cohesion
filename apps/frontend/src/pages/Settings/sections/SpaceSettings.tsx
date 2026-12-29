import { IndexDialog, type IndexTarget } from '@/features/space/IndexDialog';
import { ReloadOutlined } from '@ant-design/icons';
import { App, Button, Input, InputNumber, Select, Space, Tag, Typography } from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ChangeEvent } from 'react';
import {
  type AccountUser,
  type SpaceMember,
  type SpacePermission,
  type UserSpacePermission,
  listAccounts,
  listSpaceMembers,
  updateSpaceMembers,
} from '@/api/accounts';
import { apiFetch } from '@/api/client';
import { toApiError } from '@/api/error';
import { useAuth } from '@/features/auth/useAuth';
import { useSpaceStore } from '@/stores/spaceStore';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingGroup from '../components/SettingGroup';
import { SpaceCapacity, type SpaceUsageItem } from '../components/SpaceCapacity';
import { useTranslation } from 'react-i18next';

const { Text } = Typography;
const BYTES_PER_MB = 1024 * 1024;

interface SpaceMemberRow {
  id: number;
  username: string;
  nickname: string;
  role: string;
  assignedPermission?: SpacePermission;
}

const SpaceSettings = ({ requestedId = null, onPick }: {
  requestedId?: string | null;
  onPick?: (id: number) => void;
}) => {
  const { t, i18n } = useTranslation();
  const { message, modal } = App.useApp();
  const { user } = useAuth();
  const [indexTarget, setIndexTarget] = useState<IndexTarget>();
  const [usageLoading, setUsageLoading] = useState(true);
  const [spaceUsages, setSpaceUsages] = useState<SpaceUsageItem[]>([]);
  const [nameDrafts, setNameDrafts] = useState<Record<number, string>>({});
  const [quotaDrafts, setQuotaDrafts] = useState<Record<number, number | null>>({});
  const [rowSaving, setRowSaving] = useState<Record<number, boolean>>({});
  const memberRequest = useRef<symbol | null>(null);
  const [loadedMemberSpaceId, setLoadedMemberSpaceId] = useState<number | null>(null);
  const [memberLoading, setMemberLoading] = useState(false);
  const [memberSaving, setMemberSaving] = useState(false);
  const [memberAccounts, setMemberAccounts] = useState<AccountUser[]>([]);
  const [spaceMembers, setSpaceMembers] = useState<SpaceMember[]>([]);
  const [pickedId, setPickedId] = useState<string | null>(null);
  const selectedSpaceId = requestedId ?? pickedId;
  const [memberPermissionMap, setMemberPermissionMap] = useState<Record<number, SpacePermission | undefined>>({});
  const fetchSpaces = useSpaceStore((state) => state.fetchSpaces);
  const renameSpace = useSpaceStore((state) => state.renameSpace);
  const deleteSpace = useSpaceStore((state) => state.deleteSpace);

  const permissions = user?.permissions ?? [];
  const canReadSpaceSettings = permissions.includes('space.read');
  const canWriteSpaceSettings = permissions.includes('space.write');
  const canReadSpaceMembers = canReadSpaceSettings && permissions.includes('account.read');
  const canWriteSpaceMembers = canWriteSpaceSettings && permissions.includes('account.write');
  const current = selectedSpaceId === null ? spaceUsages[0]
    : spaceUsages.find(item => String(item.spaceId) === selectedSpaceId);
  const activeSpaceId = current?.spaceId ?? null;
  const external = useSpaceStore(state => !!state.spaces?.find(space => space.id === activeSpaceId)?.source_kind);
  const missing = selectedSpaceId !== null && !current && !usageLoading;

  const permissionLabel = useCallback((permission?: SpacePermission) => {
    switch (permission) {
      case 'read':
        return t('spaceSettings.memberPermissionRead');
      case 'write':
        return t('spaceSettings.memberPermissionWrite');
      case 'manage':
        return t('spaceSettings.memberPermissionManage');
      default:
        return t('spaceSettings.memberPermissionNone');
    }
  }, [t]);

  const loadSpaceUsage = useCallback(async () => {
    setUsageLoading(true);
    try {
      const response = await apiFetch('/api/spaces/usage');
      if (!response.ok) {
        throw await toApiError(response, t('spaceSettings.loadUsageFallback'));
      }
      const data = (await response.json()) as SpaceUsageItem[];
      setSpaceUsages(data);
      setNameDrafts(
        data.reduce<Record<number, string>>((acc, item) => {
          acc[item.spaceId] = item.spaceName;
          return acc;
        }, {})
      );
      setQuotaDrafts(
        data.reduce<Record<number, number | null>>((acc, item) => {
          acc[item.spaceId] = typeof item.quotaBytes === 'number'
            ? item.quotaBytes / BYTES_PER_MB
            : null;
          return acc;
        }, {})
      );
    } catch {
      message.error(t('spaceSettings.loadUsageFailed'));
    } finally {
      setUsageLoading(false);
    }
  }, [message, t]);

  const refreshSpaceSettings = useCallback(async () => {
    await Promise.all([
      loadSpaceUsage(),
      fetchSpaces(),
    ]);
  }, [fetchSpaces, loadSpaceUsage]);

  const loadMembers = useCallback(async (spaceId: number) => {
    const request = Symbol();
    memberRequest.current = request;
    setLoadedMemberSpaceId(null);
    setMemberLoading(true);
    try {
      const members = await listSpaceMembers(spaceId);
      const accounts = canWriteSpaceMembers ? await listAccounts() : [];
      if (request !== memberRequest.current) return;
      const nextPermissionMap: Record<number, SpacePermission | undefined> = {};
      members.forEach((member) => {
        nextPermissionMap[member.userId] = member.permission;
      });
      setMemberAccounts(accounts);
      setSpaceMembers(members);
      setMemberPermissionMap(nextPermissionMap);
      setLoadedMemberSpaceId(spaceId);
    } catch (error) {
      if (request === memberRequest.current) message.error(error instanceof Error ? error.message : t('spaceSettings.loadMembersFailed'));
    } finally {
      if (request === memberRequest.current) setMemberLoading(false);
    }
  }, [canWriteSpaceMembers, message, t]);

  useEffect(() => {
    if (!canReadSpaceSettings) {
      return;
    }
    void refreshSpaceSettings();
  }, [canReadSpaceSettings, refreshSpaceSettings]);

  useEffect(() => {
    if (!canReadSpaceMembers || !spaceUsages.length) {
      setLoadedMemberSpaceId(null);
      setMemberAccounts([]);
      setSpaceMembers([]);
      setMemberPermissionMap({});
    }
  }, [canReadSpaceMembers, spaceUsages]);

  useEffect(() => {
    if (!canReadSpaceMembers || activeSpaceId == null) {
      return;
    }
    void loadMembers(activeSpaceId);
    return () => { memberRequest.current = null; };
  }, [activeSpaceId, canReadSpaceMembers, loadMembers]);

  const handleNameDraftChange = (spaceId: number, value: string) => {
    setNameDrafts((prev) => ({
      ...prev,
      [spaceId]: value,
    }));
  };

  const handleQuotaDraftChange = (spaceId: number, value: number | null) => {
    setQuotaDrafts((prev) => ({
      ...prev,
      [spaceId]: value,
    }));
  };

  const handleMemberPermissionChange = (userId: number, value?: SpacePermission) => {
    setMemberPermissionMap((prev) => ({
      ...prev,
      [userId]: value,
    }));
  };

  const handleSaveRow = async (item: SpaceUsageItem) => {
    if (!canWriteSpaceSettings) {
      message.error(t('spaceSettings.noWritePermission'));
      return;
    }

    const nextName = (nameDrafts[item.spaceId] ?? item.spaceName).trim();
    if (nextName === '') {
      message.error(t('spaceSettings.invalidName'));
      return;
    }

    const draftMb = quotaDrafts[item.spaceId];
    const quotaBytes = typeof draftMb === 'number'
      ? Math.max(0, Math.round(draftMb * BYTES_PER_MB))
      : null;
    const currentQuotaBytes = item.quotaBytes ?? null;
    const nameChanged = nextName !== item.spaceName;
    const quotaChanged = quotaBytes !== currentQuotaBytes;

    if (!nameChanged && !quotaChanged) {
      return;
    }

    let hasMutation = false;
    setRowSaving((prev) => ({ ...prev, [item.spaceId]: true }));
    try {
      if (nameChanged) {
        await renameSpace(item.spaceId, nextName);
        hasMutation = true;
      }

      if (quotaChanged) {
        const response = await apiFetch(`/api/spaces/${item.spaceId}/quota`, {
          method: 'PATCH',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ quotaBytes }),
        });
        if (!response.ok) {
          throw await toApiError(response, t('spaceSettings.saveSpaceFallback'));
        }
        hasMutation = true;
      }

      await refreshSpaceSettings();
      message.success(t('spaceSettings.saveSpaceSuccess'));
    } catch {
      if (hasMutation) {
        await refreshSpaceSettings();
      }
      message.error(t('spaceSettings.saveSpaceFailed'));
    } finally {
      setRowSaving((prev) => ({ ...prev, [item.spaceId]: false }));
    }
  };

  const handleDeleteSpace = (item: SpaceUsageItem) => {
    if (!canWriteSpaceSettings) {
      message.error(t('spaceSettings.noWritePermission'));
      return;
    }

    modal.confirm({
      title: t('spaceSettings.deleteSpaceTitle'),
      content: t('spaceSettings.deleteSpaceDescription', { spaceName: item.spaceName }),
      okText: t('spaceSettings.deleteSpaceAction'),
      cancelText: t('spaceSettings.cancel'),
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await deleteSpace(item.spaceId);
          message.success(t('spaceSettings.deleteSpaceSuccess'));
          await loadSpaceUsage();
        } catch {
          message.error(t('spaceSettings.deleteSpaceFailed'));
        }
      },
    });
  };

  const handleSaveMembers = async () => {
    if (activeSpaceId == null || loadedMemberSpaceId !== activeSpaceId) {
      return;
    }
    if (!canWriteSpaceMembers) {
      message.error(t('spaceSettings.noMemberWritePermission'));
      return;
    }

    setMemberSaving(true);
    try {
      const payload: UserSpacePermission[] = Object.entries(memberPermissionMap)
        .filter(([, permission]) => Boolean(permission))
        .map(([userId, permission]) => ({
          userId: Number(userId),
          spaceId: activeSpaceId,
          permission: permission as SpacePermission,
        }));

      await updateSpaceMembers(activeSpaceId, payload);
      await Promise.all([
        loadMembers(activeSpaceId),
        fetchSpaces(),
      ]);
      message.success(t('spaceSettings.saveMembersSuccess'));
    } catch (error) {
      message.error(error instanceof Error ? error.message : t('spaceSettings.saveMembersFailed'));
    } finally {
      setMemberSaving(false);
    }
  };

  if (!canReadSpaceSettings) {
    return <div>{t('spaceSettings.noPermission')}</div>;
  }

  const renderSpaceEditor = (item: SpaceUsageItem) => {
    const draftName = (nameDrafts[item.spaceId] ?? item.spaceName).trim();
    const draftMb = quotaDrafts[item.spaceId];
    const quotaBytes = typeof draftMb === 'number'
      ? Math.max(0, Math.round(draftMb * BYTES_PER_MB))
      : null;
    const hasChanges = draftName !== item.spaceName || quotaBytes !== (item.quotaBytes ?? null);
    const nameInputId = `space-name-${item.spaceId}`;
    const quotaInputId = `space-quota-${item.spaceId}`;
    const saving = rowSaving[item.spaceId];

    return (
      <div className="space-settings-editor-fields">
        <div className="space-settings-field">
          <label htmlFor={nameInputId}>{t('spaceSettings.columnName')}</label>
          <Input
            id={nameInputId}
            value={nameDrafts[item.spaceId] ?? item.spaceName}
            onChange={(event: ChangeEvent<HTMLInputElement>) => handleNameDraftChange(item.spaceId, event.target.value)}
            onPressEnter={() => void handleSaveRow(item)}
            placeholder={t('spaceSettings.spaceNamePlaceholder')}
            disabled={saving}
          />
        </div>
        <div className="space-settings-field">
          <label htmlFor={quotaInputId}>{t('spaceSettings.quotaInput')}</label>
          <InputNumber
            id={quotaInputId}
            min={0}
            step={1}
            value={draftMb}
            onChange={(value: number | null) => handleQuotaDraftChange(item.spaceId, value)}
            placeholder={t('spaceSettings.unlimited')}
            disabled={saving}
          />
        </div>
        <div className="space-settings-actions">
          <Button
            type="primary"
            loading={saving}
            onClick={() => void handleSaveRow(item)}
            disabled={saving || draftName === '' || !hasChanges}
          >
            {t('spaceSettings.saveAction')}
          </Button>
          <Button
            danger
            disabled={saving}
            onClick={() => handleDeleteSpace(item)}
          >
            {t('spaceSettings.deleteSpaceAction')}
          </Button>
        </div>
      </div>
    );
  };

  const memberRows: SpaceMemberRow[] = canWriteSpaceMembers
    ? memberAccounts.map((member) => ({
      id: member.id,
      username: member.username,
      nickname: member.nickname,
      role: member.role,
      assignedPermission: memberPermissionMap[member.id],
    }))
    : spaceMembers.map((member) => ({
      id: member.userId,
      username: member.username,
      nickname: member.nickname,
      role: member.role,
      assignedPermission: member.permission,
    }));

  const memberControl = (item: SpaceMemberRow) => canWriteSpaceMembers ? (
    <Select<SpacePermission>
      aria-label={item.username + ' · ' + t('spaceSettings.memberColumnPermission')}
      disabled={memberLoading || memberSaving}
      value={memberPermissionMap[item.id]}
      allowClear
      placeholder={t('spaceSettings.memberPermissionNone')}
      className="member-permission"
      options={[
        { value: 'read', label: permissionLabel('read') },
        { value: 'write', label: permissionLabel('write') },
        { value: 'manage', label: permissionLabel('manage') },
      ]}
      onChange={(value: SpacePermission | undefined) => handleMemberPermissionChange(item.id, value)}
    />
  ) : item.assignedPermission ? (
    <Tag color="processing">{permissionLabel(item.assignedPermission)}</Tag>
  ) : (
    <Text type="secondary">{permissionLabel(undefined)}</Text>
  );
  return (
    <div className="settings-section" lang={i18n?.resolvedLanguage}>
      <SettingSectionHeader title={t('spaceSettings.sectionTitle')} subtitle={t('spaceSettings.sectionSubtitle')} />

      {indexTarget && <IndexDialog target={indexTarget} onClose={() => setIndexTarget(undefined)} />}
      <div className="settings-toolbar space-picker">
        <label htmlFor="settings-space">{t('spaceSettings.memberSpacePlaceholder')}</label>
        <Select<number>
          id="settings-space"
          disabled={memberSaving || usageLoading || !spaceUsages.length || (current && rowSaving[current.spaceId])}
          value={activeSpaceId ?? undefined}
          placeholder={t('spaceSettings.memberSpacePlaceholder')}
          aria-label={t('spaceSettings.memberSpacePlaceholder')}
          className="settings-input-compact"
          options={spaceUsages.map((item) => ({
            value: item.spaceId,
            label: item.spaceName,
          }))}
          onChange={(value: number) => {
            if (onPick) onPick(value);
            else setPickedId(String(value));
          }}
        />
        <Button icon={<ReloadOutlined />} onClick={() => void refreshSpaceSettings()} loading={usageLoading}>
          {t('spaceSettings.refresh')}
        </Button>
      </div>

      <div className={canReadSpaceMembers ? 'admin-columns' : 'admin-single'}>
        <SettingGroup title={t('spaceSettings.usageTitle')} action={current && user?.role === 'admin' && !current.unavailable
          ? <Button onClick={() => setIndexTarget({ id: current.spaceId, name: current.spaceName, settings: true })}>{t('indexing.settings')}</Button>
          : undefined}>
          {current && <SpaceCapacity item={current} />}
          {current && canWriteSpaceSettings && (
            <details key={current.spaceId} className="space-settings-editor">
              <summary>{t('spaceSettings.editSpace')}</summary>
              {renderSpaceEditor(current)}
            </details>
          )}
          {missing && <p role="status">{t('spaceSettings.targetMissing')}</p>}
          {!current && !missing && !usageLoading && <Text type="secondary">{t('spaceSettings.emptyText')}</Text>}
        </SettingGroup>
        {canReadSpaceMembers ? (
          <SettingGroup title={t('spaceSettings.memberTitle')}>
            <Space orientation="vertical" size="middle" className="settings-stack-full">
              <Space size={8} wrap>
                <Button
                  icon={<ReloadOutlined />}
                  onClick={() => activeSpaceId != null ? void loadMembers(activeSpaceId) : undefined}
                  loading={memberLoading}
                  disabled={activeSpaceId == null}
                >
                  {t('spaceSettings.refreshMembers')}
                </Button>
                {canWriteSpaceMembers ? (
                  <Button
                    type="primary"
                    onClick={() => void handleSaveMembers()}
                    loading={memberSaving}
                    disabled={memberLoading || activeSpaceId == null || loadedMemberSpaceId !== activeSpaceId}
                  >
                    {t('spaceSettings.saveMembersAction')}
                  </Button>
                ) : null}
              </Space>
              <Text type="secondary">
                {canWriteSpaceMembers ? t('spaceSettings.memberDescription') : t('spaceSettings.memberReadOnlyDescription')}
              </Text>
              {activeSpaceId == null ? (
                !missing && <Text type="secondary">{t('spaceSettings.memberEmptySpaces')}</Text>
              ) : (
                <div aria-busy={memberLoading}>
                  {loadedMemberSpaceId === activeSpaceId && (memberRows.length ? memberRows.map(item => (
                    <div className="member-row" key={item.id}>
                      <div>
                        <strong>{item.nickname || item.username}</strong>
                        <small>{item.nickname && <bdi>{item.username}</bdi>} {item.role && <span>{item.role}</span>}</small>
                        {item.role === 'admin' && <small>{t('spaceSettings.adminAccess')}</small>}
                        {external && <small>{t('spaceSettings.externalReadOnly')}</small>}
                      </div>
                      {memberControl(item)}
                    </div>
                  )) : <Text type="secondary">{t('spaceSettings.memberEmptyAccounts')}</Text>)}
                </div>
              )}
            </Space>
          </SettingGroup>
        ) : null}
      </div>
      {current && spaceUsages.length > 1 && <details className="settings-card admin-disclosure">
        <summary>{t('settingsPage.admin.compareUsage')}</summary>
        <div className="space-settings-usage-list">
          {spaceUsages.filter(item => item.spaceId !== activeSpaceId).map(item => (
            <article className="space-settings-usage-item" key={item.spaceId}>
              <h3>{item.spaceName}</h3>
              <SpaceCapacity item={item} />
            </article>
          ))}
        </div>
      </details>}
    </div>
  );
};

export default SpaceSettings;
