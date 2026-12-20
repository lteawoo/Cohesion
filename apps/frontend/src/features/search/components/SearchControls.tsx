import { useState } from 'react';
import { Button, Input, Modal, Select, Tooltip } from 'antd';
import { FilterOutlined } from '@ant-design/icons';
import { useSearchParams } from 'react-router';
import { useTranslation } from 'react-i18next';
import { useBrowseStore } from '@/stores/browseStore';
import { useSpaceStore } from '@/stores/spaceStore';
import FileSortSelect from '@/features/browse/components/FolderContent/FileSortSelect';
import type { SortConfig } from '@/features/browse/types';
import './searchControls.css';

const fields = ['spaceId', 'folder', 'kind', 'ext', 'from', 'until', 'minSize', 'maxSize'] as const;
const kinds = ['file', 'folder', 'image', 'video', 'audio', 'document', 'archive'] as const;

function localDate(value: string | null, end: boolean) {
  if (!value) return '';
  const date = new Date(Number(value) * 1000);
  if (!Number.isFinite(date.getTime())) return '';
  if (end) date.setDate(date.getDate() - 1);
  return [date.getFullYear(), String(date.getMonth()+1).padStart(2, '0'), String(date.getDate()).padStart(2, '0')].join('-');
}

function epoch(value: string, end: boolean) {
  const date = new Date(value + 'T00:00:00');
  if (end) date.setDate(date.getDate()+1);
  return String(date.getTime()/1000);
}

function readFilters(params: URLSearchParams) {
  return {
    spaceId: params.get('spaceId') ?? '', folder: params.get('folder') ?? '',
    kind: params.get('kind') ?? '', ext: params.get('ext') ?? '',
    from: localDate(params.get('from'), false), until: localDate(params.get('until'), true),
    minSize: params.get('minSize') ?? '', maxSize: params.get('maxSize') ?? '',
  };
}

export default function SearchControls() {
  const { t } = useTranslation();
  const [params, update] = useSearchParams();
  const spaces = useSpaceStore(s => s.spaces).filter(space => !space.source_kind);
  const current = useBrowseStore(s => s.selectedSpace);
  const path = useBrowseStore(s => s.selectedPath);
  const [draft, setDraft] = useState<ReturnType<typeof readFilters> | null>(null);
  const sort = params.get('sort') ?? '';
  const field = sort.replace(/^-/, '');
  const order: SortConfig | null = field === 'name' || field === 'modTime' || field === 'size'
    ? { sortBy: field, sortOrder: sort.startsWith('-') ? 'descend' : 'ascend' } : null;
  const changeSort = (value?: SortConfig) => {
    const next = new URLSearchParams(params);
    if (value) next.set('sort', (value.sortOrder === 'descend' ? '-' : '') + value.sortBy);
    else next.delete('sort');
    update(next);
  };
  const active = fields.some(key => params.has(key));
  const invalid = draft && ((draft.from && draft.until && draft.from > draft.until)
    || (draft.minSize && draft.maxSize && Number(draft.minSize) > Number(draft.maxSize)));
  const save = () => {
    if (!draft || invalid) return;
    const next = new URLSearchParams(params);
    for (const key of fields) {
      let value = draft[key].trim();
      if (key === 'folder') value = value.replace(/^\/+|\/+$/g, '');
      if (value && (key === 'from' || key === 'until')) value = epoch(value, key === 'until');
      if (value) next.set(key, value);
      else next.delete(key);
    }
    update(next);
    setDraft(null);
  };
  return <>
    <FileSortSelect value={order} onChange={changeSort} defaultOrder={{ label: t('searchFilters.relevance'), select: () => changeSort() }} />
    <Tooltip title={t('searchFilters.title')}>
      <Button type={active ? 'primary' : 'default'} aria-pressed={active} icon={<FilterOutlined />}
        aria-label={t('searchFilters.title')} onClick={() => setDraft(readFilters(params))} />
    </Tooltip>
    <Modal open={!!draft} title={t('searchFilters.title')} onCancel={() => setDraft(null)}
      width={480} centered footer={null} destroyOnHidden>
      {draft && <form className="search-conditions" onSubmit={e => {e.preventDefault(); save();}}>
        <label>{t('searchFilters.scope')}
          <Select aria-label={t('searchFilters.scope')} value={draft.spaceId}
            options={[{ value: '', label: t('searchFilters.all') }, ...spaces.map(s => ({ value: String(s.id), label: s.space_name }))]}
            onChange={(spaceId: string) => setDraft({ ...draft, spaceId, folder: '' })} />
        </label>
        {current && !current.source_kind && path && spaces.some(s => s.id === current.id) &&
          <Button size="small" onClick={() => setDraft({ ...draft, spaceId: String(current.id), folder: path })}>
            {t('searchFilters.current')}
          </Button>}
        {draft.spaceId && <label>{t('searchFilters.folderPath')}
          <Input value={draft.folder} placeholder={t('searchFilters.folderHint')} onChange={(e: React.ChangeEvent<HTMLInputElement>) => setDraft({ ...draft, folder: e.target.value })} />
        </label>}
        <div>
          <label>{t('searchFilters.kind')}
            <Select aria-label={t('searchFilters.kind')} value={draft.kind}
              options={[{ value: '', label: t('searchFilters.any') }, ...kinds.map(value => ({ value, label: t(`searchFilters.${value}`) }))]}
              onChange={(kind: string) => setDraft({ ...draft, kind, ext: kind === 'folder' ? '' : draft.ext })} />
          </label>
          <label>{t('searchFilters.ext')}
            <Input value={draft.ext} disabled={draft.kind === 'folder'} placeholder="pdf" maxLength={64}
              onChange={(e: React.ChangeEvent<HTMLInputElement>) => setDraft({ ...draft, ext: e.target.value })} />
          </label>
        </div>
        <div>{(['from','until'] as const).map(key => <label key={key}>{t(`searchFilters.${key}`)}
          <Input type="date" value={draft[key]} onChange={(e: React.ChangeEvent<HTMLInputElement>) => setDraft({ ...draft, [key]: e.target.value })} />
        </label>)}</div>
        <div>{(['minSize','maxSize'] as const).map(key => <label key={key}>{t(`searchFilters.${key}`)}
          <Input type="number" min={0} step={1} max={Number.MAX_SAFE_INTEGER} value={draft[key]}
            onChange={(e: React.ChangeEvent<HTMLInputElement>) => setDraft({ ...draft, [key]: e.target.value })} />
        </label>)}</div>
        {invalid && <span role="alert">{t('searchFilters.range')}</span>}
        <footer>
          <Button onClick={() => setDraft(readFilters(new URLSearchParams()))}>{t('searchFilters.reset')}</Button>
          <Button onClick={() => setDraft(null)}>{t('folderContent.cancel')}</Button>
          <Button htmlType="submit" type="primary" disabled={!!invalid}>{t('searchFilters.apply')}</Button>
        </footer>
      </form>}
    </Modal>
  </>;
}
