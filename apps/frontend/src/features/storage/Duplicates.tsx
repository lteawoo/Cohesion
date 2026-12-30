import { Fragment, useId, useMemo, useState, type ReactNode } from 'react';
import { CloseOutlined, DeleteOutlined, RightOutlined, SafetyOutlined } from '@ant-design/icons';
import { Button, Modal, Tooltip } from 'antd';
import { useTranslation } from 'react-i18next';
import { formatSize } from '@/features/browse/constants';
import '@/features/browse/components/collectionFileView.css';
import type { Entry } from './model';
import './duplicates.css';

type IndexedEntry = Entry & { i: number };
interface DuplicateProps {
  rows: IndexedEntry[];
  row: (file: IndexedEntry) => ReactNode;
  limit: number;
  onMore: () => void;
  canSuggest: (file: IndexedEntry) => boolean;
  onSuggest: (ids: number[]) => void;
  selected: number[];
}

const size = (bytes: number) => formatSize(bytes).replace(/([KMGT])B$/, '$1iB');
const batchLimit = 100;

export function Duplicates({
  rows,
  row,
  limit,
  onMore,
  canSuggest,
  onSuggest,
  selected,
}: DuplicateProps) {
  const { t } = useTranslation();
  const id = useId();
  const [collapsed, setCollapsed] = useState<Set<number>>(new Set());
  const counts = useMemo(() => {
    const groups = new Map<number, number>();
    for (const file of rows) {
      if (file.group) groups.set(file.group, (groups.get(file.group) ?? 0) + 1);
    }
    return groups;
  }, [rows]);

  if (!counts.size) return <p role="status">{t('storage.duplicateNone')}</p>;
  const visible = new Map<number, IndexedEntry[]>();
  const suggestions: number[] = [];
  const selection = new Set(selected);
  for (const file of rows.slice(0, limit)) {
    if (!file.group) continue;
    const group = visible.get(file.group) ?? [];
    group.push(file);
    visible.set(file.group, group);
    if (suggestions.length < batchLimit && !collapsed.has(file.group) && canSuggest(file)) {
      suggestions.push(file.i);
    }
  }

  function toggle(group: number) {
    setCollapsed((previous) => {
      const next = new Set(previous);
      if (next.has(group)) next.delete(group);
      else next.add(group);
      return next;
    });
  }

  return (
    <div className="storage-duplicates">
      <div className="storage-duplicates-tools">
        <strong>{t('storage.duplicateGroups', { count: counts.size })}</strong>
        <Tooltip title={t(suggestions.length ? 'storage.suggestion' : 'storage.none')}>
          <Button disabled={!suggestions.length} onClick={() => onSuggest(suggestions)}>
            {t('storage.recommend')}
          </Button>
        </Tooltip>
      </div>
      {Array.from(visible, ([group, entries]) => {
        const count = counts.get(group)!;
        const expanded = !collapsed.has(group);
        const name = entries[0].path.split('/').pop();
        const picked = entries.filter((f) => selection.has(f.i)).length;
        const listId = id + '-' + group;
        return (
          <section className="storage-duplicate-group" key={group}>
            <h3>
              <button
                type="button"
                aria-expanded={expanded}
                aria-controls={listId}
                onClick={() => toggle(group)}
              >
                <RightOutlined aria-hidden="true" />
                <span className="storage-duplicate-name" title={name}>
                  {name}
                </span>
                <span className="storage-duplicate-count">
                  {t(count === entries.length ? 'storage.duplicateCount' : 'storage.duplicatePart', {
                    count,
                    shown: entries.length,
                  })}
                  {picked > 0 && ' · ' + t('folderContent.selectedCount', { count: picked })}
                </span>
                <span className="storage-duplicate-size">
                  {t('storage.duplicateSize', { size: size(entries[0].size * (count - 1)) })}
                </span>
              </button>
            </h3>
            <div id={listId} hidden={!expanded}>
              {expanded && entries.map((file) => <Fragment key={file.i}>{row(file)}</Fragment>)}
            </div>
          </section>
        );
      })}
      {limit < rows.length && (
        <Button block onClick={onMore}>
          {t('storage.more')}
        </Button>
      )}
    </div>
  );
}

interface CleanupProps {
  files: Entry[];
  selected: number[];
  keepers: Map<number, number>;
  name: (id: number) => string;
  clear: () => void;
  move: () => Promise<void>;
  busy: boolean;
}

export function CleanupBar({ files, selected, keepers, name, clear, move, busy }: CleanupProps) {
  const { t } = useTranslation();
  const [review, setReview] = useState<string>();
  const retained = new Set<number>();
  let bytes = 0;
  let valid = selected.length <= batchLimit;
  for (const index of selected) {
    const file = files[index];
    if (!file) {
      valid = false;
      continue;
    }
    bytes += file.size;
    if (file.group) {
      const keeper = keepers.get(file.group);
      if (keeper === undefined || files[keeper]?.group !== file.group || selected.includes(keeper))
        valid = false;
      else retained.add(keeper);
    }
  }
  if (!selected.length) return null;
  const signature = JSON.stringify([selected, [...retained]]);
  const summary = t('folderContent.selectedCount', { count: selected.length }) + ' · ' + size(bytes);
  const paths = (ids: number[]) => (
    <ul>
      {ids.map((index) => {
        const file = files[index];
        return (
          file && (
            <li key={index}>
              <span>{name(file.spaceId)}</span> / <bdi>{file.path.split('/').join(' / ')}</bdi>
            </li>
          )
        );
      })}
    </ul>
  );

  return (
    <div className="collection-selection storage-cleanup" role="group" aria-label={summary}>
      <span role="status">{summary}</span>
      <Tooltip title={valid ? t('storage.move') : t('storage.duplicateChanged')}>
        <Button
          danger
          type="text"
          disabled={busy || !valid}
          icon={<DeleteOutlined />}
          onClick={() => setReview(signature)}
          aria-label={t('storage.move')}
        >
          <span className="storage-cleanup-label">{t('storage.move')}</span>
        </Button>
      </Tooltip>
      <Button
        type="text"
        disabled={busy}
        icon={<CloseOutlined />}
        title={t('storage.clear')}
        aria-label={t('storage.clear')}
        onClick={clear}
      />
      <Modal
        title={t('storage.confirm')}
        open={valid && review === signature}
        destroyOnHidden
        okText={t('storage.move')}
        okButtonProps={{ danger: true }}
        cancelText={t('storage.stop')}
        cancelButtonProps={{ disabled: busy, autoFocus: true }}
        closable={!busy}
        keyboard={!busy}
        maskClosable={!busy}
        confirmLoading={busy}
        onCancel={() => setReview(undefined)}
        onOk={async () => {
          if (!busy && valid && review === signature) {
            await move();
            setReview(undefined);
          }
        }}
      >
        <div className="storage-cleanup-review">
          <section>
            <strong>
              <DeleteOutlined /> {t('storage.duplicateTargets')} · {summary}
            </strong>
            {paths(selected)}
          </section>
          {retained.size > 0 && (
            <section>
              <strong>
                <SafetyOutlined /> {t('storage.duplicateKeepers')}
              </strong>
              {paths([...retained])}
            </section>
          )}
          <div>{t('storage.warning')}</div>
        </div>
      </Modal>
    </div>
  );
}
