import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent } from 'react';
import { App, Button, Input, Pagination, Select, Space, Spin, Tag, Typography } from 'antd';
import SettingsDetail from '../components/SettingsDetail';
import {
  cleanupAuditLogs,
  exportAuditLogsCsv,
  getAuditLog,
  listAuditLogs,
  type AuditLogItem,
  type AuditLogListParams,
  type AuditResult,
} from '@/api/audit';
import { useAuth } from '@/features/auth/useAuth';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingGroup from '../components/SettingGroup';
import SettingRow from '../components/SettingRow';
import { useTranslation } from 'react-i18next';

const { Text } = Typography;

const DEFAULT_PAGE_SIZE = 20;

interface AuditFilterState {
  from: string;
  to: string;
  user: string;
  action: string;
  spaceId: string;
  result?: AuditResult;
}

const defaultFilterState: AuditFilterState = {
  from: '',
  to: '',
  user: '',
  action: '',
  spaceId: '',
  result: undefined,
};

function toRFC3339(value: string): string | undefined {
  const trimmed = value.trim();
  if (trimmed === '') {
    return undefined;
  }
  const parsed = new Date(trimmed);
  if (Number.isNaN(parsed.getTime())) {
    return undefined;
  }
  return parsed.toISOString();
}

function formatDateTime(value: string): string {
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return value;
  }
  return parsed.toLocaleString();
}

function buildAuditListParams(targetPage: number, targetPageSize: number, targetFilters: AuditFilterState): AuditLogListParams {
  const requestParams: AuditLogListParams = {
    page: targetPage,
    pageSize: targetPageSize,
  };

  const from = toRFC3339(targetFilters.from);
  const to = toRFC3339(targetFilters.to);
  if (from) {
    requestParams.from = from;
  }
  if (to) {
    requestParams.to = to;
  }

  const user = targetFilters.user.trim();
  if (user !== '') {
    requestParams.user = user;
  }
  const action = targetFilters.action.trim();
  if (action !== '') {
    requestParams.action = action;
  }
  const spaceID = Number.parseInt(targetFilters.spaceId.trim(), 10);
  if (!Number.isNaN(spaceID) && spaceID > 0) {
    requestParams.spaceId = spaceID;
  }
  if (targetFilters.result) {
    requestParams.result = targetFilters.result;
  }

  return requestParams;
}

function triggerBlobDownload(blob: Blob, filename: string) {
  const objectUrl = window.URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = objectUrl;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);
  window.URL.revokeObjectURL(objectUrl);
}

const resultTagColor: Record<AuditResult, string> = {
  success: 'green',
  partial: 'gold',
  failure: 'red',
  denied: 'volcano',
};

const AuditLogsSettings = () => {
  const { t } = useTranslation();
  const { user } = useAuth();
  const { message, modal } = App.useApp();
  const [filters, setFilters] = useState<AuditFilterState>(defaultFilterState);
  const [appliedFilters, setAppliedFilters] = useState<AuditFilterState>(defaultFilterState);
  const [items, setItems] = useState<AuditLogItem[]>([]);
  const [total, setTotal] = useState(0);
  const [retentionDays, setRetentionDays] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(DEFAULT_PAGE_SIZE);
  const [loading, setLoading] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [cleaning, setCleaning] = useState(false);
  const [selectedLog, setSelectedLog] = useState<AuditLogItem | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const listRequest = useRef(0);
  const detailRequest = useRef(0);
  const closeDetail = useCallback(() => {
    detailRequest.current++;
    setDetailLoading(false);
    setSelectedLog(null);
  }, []);
  const canCleanup = (user?.permissions ?? []).includes('account.write');

  const fetchLogs = useCallback(async (targetPage: number, targetPageSize: number, targetFilters: AuditFilterState) => {
    const request = ++listRequest.current;
    const requestParams = buildAuditListParams(targetPage, targetPageSize, targetFilters);

    setLoading(true);
    try {
      const response = await listAuditLogs(requestParams);
      if (request !== listRequest.current) return;
      setItems(response.items);
      setTotal(response.total);
      setRetentionDays(response.retentionDays);
      closeDetail();
    } catch (error) {
      if (request === listRequest.current) message.error(error instanceof Error ? error.message : t('auditSettings.loadFailed'));
    } finally {
      if (request === listRequest.current) setLoading(false);
    }
  }, [closeDetail, message, t]);

  useEffect(() => {
    void fetchLogs(page, pageSize, appliedFilters);

  }, [appliedFilters, fetchLogs, page, pageSize]);

  const resultOptions = useMemo(
    () => ([
      { value: 'success', label: t('auditSettings.resultSuccess') },
      { value: 'partial', label: t('auditSettings.resultPartial') },
      { value: 'failure', label: t('auditSettings.resultFailure') },
      { value: 'denied', label: t('auditSettings.resultDenied') },
    ] as const),
    [t]
  );

  const handleSelectLog = useCallback(async (record: AuditLogItem) => {
    const request = ++detailRequest.current;
    setSelectedLog(record);
    setDetailLoading(true);
    try {
      const detail = await getAuditLog(record.id);
      if (request === detailRequest.current) setSelectedLog(detail);
    } catch (error) {
      if (request === detailRequest.current) message.error(error instanceof Error ? error.message : t('auditSettings.loadDetailFailed'));
    } finally {
      if (request === detailRequest.current) setDetailLoading(false);
    }
  }, [message, t]);

  const handleSearch = () => {
    setPage(1);
    setAppliedFilters(filters);
  };

  const handleReset = () => {
    setFilters(defaultFilterState);
    setAppliedFilters(defaultFilterState);
    setPage(1);
    setPageSize(DEFAULT_PAGE_SIZE);
  };

  const handleExport = async () => {
    setExporting(true);
    try {
      const requestParams = buildAuditListParams(page, pageSize, appliedFilters);
      delete requestParams.page;
      delete requestParams.pageSize;
      const response = await exportAuditLogsCsv(requestParams);
      triggerBlobDownload(response.blob, response.filename);
      message.success(t('auditSettings.exportSuccess'));
    } catch (error) {
      message.error(error instanceof Error ? error.message : t('auditSettings.exportFailed'));
    } finally {
      setExporting(false);
    }
  };

  const handleCleanup = () => {
    if (retentionDays <= 0) {
      message.error(t('auditSettings.cleanupDisabled'));
      return;
    }

    const cutoff = new Date();
    cutoff.setUTCDate(cutoff.getUTCDate() - retentionDays);

    modal.confirm({
      title: t('auditSettings.cleanupTitle'),
      content: t('auditSettings.cleanupConfirmDescription', {
        days: retentionDays,
        cutoff: formatDateTime(cutoff.toISOString()),
      }),
      okText: t('auditSettings.cleanupAction'),
      cancelText: t('auditSettings.cancel'),
      okButtonProps: { danger: true },
      onOk: async () => {
        setCleaning(true);
        try {
          const response = await cleanupAuditLogs();
          closeDetail();
          setPage(1);
          await fetchLogs(1, pageSize, appliedFilters);
          message.success(t('auditSettings.cleanupSuccess', { count: response.deletedCount }));
        } catch (error) {
          message.error(error instanceof Error ? error.message : t('auditSettings.cleanupFailed'));
        } finally {
          setCleaning(false);
        }
      },
    });
  };

  const retentionMessage = retentionDays > 0
    ? t('auditSettings.retentionEnabled', { days: retentionDays })
    : t('auditSettings.retentionDisabled');

  return (
    <div className="settings-section">
      <div className="settings-toolbar">
        <SettingSectionHeader
          title={t('auditSettings.sectionTitle')}
          subtitle={t('auditSettings.sectionSubtitle')}
        />
        <Button onClick={() => void handleExport()} loading={exporting}>
          {t('auditSettings.exportAction')}
        </Button>
      </div>

      <details className="settings-card admin-disclosure">
        <summary>
          {t('settingsPage.admin.filters')}
          {Object.values(appliedFilters).some(Boolean) && <Tag>{t('settingsPage.admin.applied')}</Tag>}
        </summary>
        <div className="settings-audit-filters">
          <label className="settings-label-stack">
            <span>{t('auditSettings.fromPlaceholder')}</span>
            <Input
              type="datetime-local"
              value={filters.from}
              onChange={(event: ChangeEvent<HTMLInputElement>) => setFilters((prev) => ({ ...prev, from: event.target.value }))}
            />
          </label>
          <label className="settings-label-stack">
            <span>{t('auditSettings.toPlaceholder')}</span>
            <Input
              type="datetime-local"
              value={filters.to}
              onChange={(event: ChangeEvent<HTMLInputElement>) => setFilters((prev) => ({ ...prev, to: event.target.value }))}
            />
          </label>
          <Input
            aria-label={t('auditSettings.userPlaceholder')}
            value={filters.user}
            onChange={(event: ChangeEvent<HTMLInputElement>) => setFilters((prev) => ({ ...prev, user: event.target.value }))}
            placeholder={t('auditSettings.userPlaceholder')}
            allowClear
          />
          <Input
            aria-label={t('auditSettings.actionPlaceholder')}
            value={filters.action}
            onChange={(event: ChangeEvent<HTMLInputElement>) => setFilters((prev) => ({ ...prev, action: event.target.value }))}
            placeholder={t('auditSettings.actionPlaceholder')}
            allowClear
          />
          <Input
            aria-label={t('auditSettings.spacePlaceholder')}
            value={filters.spaceId}
            onChange={(event: ChangeEvent<HTMLInputElement>) => setFilters((prev) => ({ ...prev, spaceId: event.target.value }))}
            placeholder={t('auditSettings.spacePlaceholder')}
            allowClear
          />
          <Select<AuditResult>
            aria-label={t('auditSettings.resultPlaceholder')}
            value={filters.result}
            onChange={(value: AuditResult | undefined) => setFilters((prev) => ({ ...prev, result: value }))}
            allowClear
            placeholder={t('auditSettings.resultPlaceholder')}
            options={resultOptions}
          />
        </div>
        <Space size="small" wrap>
          <Button type="primary" onClick={handleSearch}>
            {t('auditSettings.search')}
          </Button>
          <Button onClick={handleReset}>
            {t('auditSettings.reset')}
          </Button>
        </Space>
      </details>

      <div className="settings-split audit-layout">
        <SettingGroup title={t('auditSettings.listTitle')}>
          <Spin spinning={loading}>
            {items.map(record => (
              <button key={record.id} type="button" className="settings-choice audit-event"
                aria-current={selectedLog?.id === record.id || undefined}
                aria-pressed={selectedLog?.id === record.id}
                onClick={() => void handleSelectLog(record)}>
                <span className="settings-toolbar">
                  <strong>{record.action}</strong>
                  <Tag color={resultTagColor[record.result]}>{t(`auditSettings.result.${record.result}`)}</Tag>
                </span>
                <span>{record.target}</span>
                <span className="settings-toolbar">
                  <small>{record.actor}</small>
                  <small>{formatDateTime(record.occurredAt)}</small>
                </span>
              </button>
            ))}
            {!loading && !items.length && <Text type="secondary">{t('auditSettings.emptyLogs')}</Text>}
          </Spin>
          <Pagination
            className="settings-table-pagination"
            current={page}
            pageSize={pageSize}
            total={total}
            showSizeChanger
            pageSizeOptions={[10, 20, 50, 100]}
            onChange={(nextPage: number, nextPageSize: number) => {
              setPage(nextPage);
              setPageSize(nextPageSize);
            }}
            showTotal={(value: number) => t('auditSettings.totalCount', { count: value })}
            size="small"
            showLessItems
          />
        </SettingGroup>

        <SettingsDetail title={t('auditSettings.detailTitle')} open={!!selectedLog} onClose={closeDetail}>
          <section aria-label={t('auditSettings.detailTitle')}>
            <h2>{t('auditSettings.detailTitle')}</h2>
            <Spin spinning={detailLoading}>
              {selectedLog ? (
                <div className="settings-audit-detail settings-section--compact">
                  <Space size={8} wrap className="settings-audit-detail-summary">
                    <h3 className="settings-audit-detail-action"><code>{selectedLog.action}</code></h3>
                    <Tag color={resultTagColor[selectedLog.result]}>
                      {t(`auditSettings.result.${selectedLog.result}`)}
                    </Tag>
                  </Space>
                  <div className="settings-row-list">
                    <SettingRow left={t('auditSettings.columnOccurredAt')} right={formatDateTime(selectedLog.occurredAt)} />
                    <SettingRow left={t('auditSettings.columnActor')} right={selectedLog.actor} />
                    <SettingRow left={t('auditSettings.columnSpace')} right={selectedLog.spaceId ?? '—'} />
                    <SettingRow left={t('auditSettings.columnTarget')} right={selectedLog.target} />
                    <SettingRow
                      left={t('auditSettings.columnRequestId')}
                      right={<Text type="secondary">{selectedLog.requestId}</Text>}
                    />
                  </div>
                  <div className="settings-audit-detail-metadata">
                    <h3>{t('auditSettings.metadataTitle')}</h3>
                    <pre>{JSON.stringify(selectedLog.metadata, null, 2)}</pre>
                  </div>
                </div>
              ) : (
                <Text type="secondary">{t('auditSettings.selectRowHint')}</Text>
              )}
            </Spin>
          </section>
        </SettingsDetail>
      </div>
      <SettingGroup title={t('settingsPage.admin.retention')}>
        <div className="settings-toolbar">
          <Text type="secondary">{retentionMessage}</Text>
          {canCleanup && (
            <Button danger onClick={handleCleanup} loading={cleaning}>
              {t('auditSettings.cleanupAction')}
            </Button>
          )}
        </div>
      </SettingGroup>
    </div>
  );
};

export default AuditLogsSettings;
