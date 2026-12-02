import { ArrowDownOutlined, ArrowUpOutlined, EllipsisOutlined, SearchOutlined } from '@ant-design/icons';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { publicLinkAddress } from '@/api/publicLink';
import { formatSize } from '@/features/browse/constants';
import type { ActiveShare, MyShare, ShareChange, ShareView } from './api';
import ShareDialog from './ShareDialog';
import type { ShareDialogSelection } from './ShareDialog';
import { dayMs, expiringSoonMs, hourMs, minuteMs, shareDeadline } from './shareTime';
import { useMyShares } from './useMyShares';
import './myShares.css';

function ShareTime({ timestamp, active, now }: { timestamp: number; active: boolean; now: number }) {
  const { i18n } = useTranslation();
  const date = new Date(timestamp * 1000);
  const exact = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }).format(date);
  const short = new Intl.DateTimeFormat(i18n.language, {
    month: 'short',
    day: 'numeric',
    year: date.getFullYear() !== new Date(now).getFullYear() ? 'numeric' : undefined,
  }).format(date);
  return (
    <time dateTime={date.toISOString()} title={active ? exact : undefined} aria-label={active ? exact : undefined}>
      {active ? short : exact}
    </time>
  );
}

interface ShareRowProps {
  item: MyShare;
  now: number;
  onCopy: (item: ActiveShare, name: string, opener: HTMLButtonElement) => void;
  onAction: (selection: ShareDialogSelection, opener: HTMLButtonElement) => void;
}

function ShareRow({ item, now, onCopy, onAction }: ShareRowProps) {
  const { t } = useTranslation();
  const isDownload = item.kind === 'download';
  const name = isDownload && item.itemCount > 1
    ? t('myShares.bundleName', { name: item.name, count: item.itemCount - 1 })
    : item.name;
  const symbol = isDownload ? <ArrowUpOutlined rotate={45} /> : <ArrowDownOutlined rotate={45} />;
  const amount = isDownload
    ? t('myShares.files', { count: item.itemCount })
    : 'closedAt' in item ? t('myShares.finalReceived', { count: item.itemCount }) : t('myShares.received');
  const byteCount = formatSize(item.byteCount).replace(' ', '\u00a0');
  const byteLimit = 'byteLimit' in item && item.byteLimit ? formatSize(item.byteLimit).replace(' ', '\u00a0') : '';
  const bytes = byteLimit ? `${byteCount} / ${byteLimit}` : byteCount;
  const path = item.path ?? '';
  const folderPath = isDownload || path.endsWith(`/${item.name}`) || path === item.name
    ? path.slice(0, Math.max(0, path.lastIndexOf('/')))
    : path;
  const space = folderPath && folderPath !== '.' ? `${item.spaceName} / ${folderPath}` : item.spaceName;
  const active = 'expires' in item;
  const remaining = shareDeadline(item) - now;
  const soon = active && remaining <= expiringSoonMs;
  const remainingLabel = remaining >= dayMs
    ? t('myShares.remainingDays', { count: Math.ceil(remaining / dayMs) })
    : remaining >= hourMs
      ? t('myShares.remainingHours', { count: Math.ceil(remaining / hourMs) })
      : t('myShares.remainingMinutes', { count: Math.ceil(remaining / minuteMs) });

  return (
    <li className="my-shares-row">
      <div className="my-shares-name">
        <span className="my-shares-symbol" aria-hidden="true">{symbol}</span>
        <div>
          <strong>{name}</strong>
          <span className="my-shares-meta">{t(`myShares.${item.kind}`)} · {space}</span>
        </div>
      </div>
      <div className="my-shares-usage">
        <span>{amount}</span><span>{bytes}</span>
      </div>
      <div className="my-shares-expiration">
        <span className={soon ? 'my-shares-soon' : undefined}>{active ? remainingLabel : t(`myShares.${item.reason}`)}</span>
        <ShareTime timestamp={active ? item.expires : item.closedAt} active={active} now={now} />
      </div>
      <div className="my-shares-actions">
        {active && (
          <button
            type="button"
            className="my-shares-button"
            aria-label={t('myShares.copyNamed', { name })}
            onClick={(event) => onCopy(item, name, event.currentTarget)}
          >
            {t('myShares.copy')}
          </button>
        )}
        <button
          type="button"
          className="my-shares-more"
          aria-label={t(active ? 'myShares.manageNamed' : 'myShares.removeNamed', { name })}
          title={t(active ? 'myShares.manage' : 'myShares.remove')}
          onClick={(event) => onAction({ action: active ? 'manage' : 'remove', item, name }, event.currentTarget)}
        >
          <EllipsisOutlined aria-hidden="true" />
        </button>
      </div>
    </li>
  );
}

function MySharesView({ view }: { view: ShareView }) {
  const { t, i18n } = useTranslation();
  const [params, setParams] = useSearchParams();
  const { items, error, now, reload, applyChange } = useMyShares(view);
  const [notice, setNotice] = useState<'copied' | 'saved' | 'ended' | 'removed' | 'unavailable' | null>(null);
  const [selection, setSelection] = useState<ShareDialogSelection | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const openerRef = useRef<HTMLButtonElement | null>(null);
  const history = view === 'history';
  const query = params.get('q') ?? '';
  const kind = params.get('kind') ?? '';
  const status = params.get('status') ?? '';
  const search = query.trim().toLocaleLowerCase(i18n.language);
  const selectedItem = selection && items?.find((item) => item.id === selection.item.id && item.kind === selection.item.kind);
  const visible = (items ?? []).filter((item) => {
    if (shareDeadline(item) <= now || (kind && kind !== item.kind)) return false;
    if (status === 'soon' && shareDeadline(item) - now > expiringSoonMs) return false;
    if ('reason' in item && status && status !== item.reason) return false;
    return [item.name, item.spaceName, item.path].some((value) => value?.toLocaleLowerCase(i18n.language).includes(search));
  });

  function updateFilter(name: string, value: string) {
    const next = new URLSearchParams(params);
    if (value) next.set(name, value);
    else next.delete(name);
    setParams(next, { replace: true });
  }

  function openDialog(nextSelection: ShareDialogSelection, opener: HTMLButtonElement) {
    if (shareDeadline(nextSelection.item) <= Date.now()) {
      setNotice('unavailable');
      reload();
      return;
    }
    openerRef.current = opener;
    setSelection(nextSelection);
    setNotice(null);
  }

  function closeDialog(restoreOpener = true) {
    const opener = openerRef.current;
    setSelection(null);
    // Wait for React to close the modal and update the list after a removal.
    window.requestAnimationFrame(() => {
      if (restoreOpener && opener?.isConnected) opener.focus({ preventScroll: true });
      else searchRef.current?.focus({ preventScroll: true });
    });
  }

  async function copy(item: ActiveShare, name: string, opener: HTMLButtonElement) {
    if (shareDeadline(item) <= Date.now()) {
      setNotice('unavailable');
      reload();
      return;
    }
    const address = publicLinkAddress(item.kind === 'download' ? '/share' : '/request', item.token, item.publicOrigin);
    setNotice(null);
    try {
      await navigator.clipboard.writeText(address);
      setNotice('copied');
    } catch {
      openDialog({ item, name, action: 'copy', address }, opener);
    }
  }

  function complete(item: MyShare, change: ShareChange) {
    applyChange(item, change);
    const notices = { edit: 'saved', end: 'ended', remove: 'removed' } as const;
    setNotice(notices[change.type]);
  }

  return (
    <>
      <div className="my-shares-tools">
        <div className="my-shares-search">
          <SearchOutlined aria-hidden="true" />
          <input
            type="search"
            ref={searchRef}
            aria-label={t('myShares.search')}
            placeholder={t('myShares.search')}
            value={query}
            onChange={(event) => updateFilter('q', event.target.value)}
          />
        </div>
        <select aria-label={t('myShares.kind')} value={kind} onChange={(event) => updateFilter('kind', event.target.value)}>
          <option value="">{t('myShares.allKinds')}</option>
          <option value="download">{t('myShares.download')}</option>
          <option value="request">{t('myShares.request')}</option>
        </select>
        <select
          aria-label={t(history ? 'myShares.reason' : 'myShares.status')}
          value={status}
          onChange={(event) => updateFilter('status', event.target.value)}
        >
          <option value="">{t(history ? 'myShares.allReasons' : 'myShares.allStatuses')}</option>
          {history
            ? <>
                <option value="revoked">{t('myShares.revoked')}</option>
                <option value="expired">{t('myShares.expired')}</option>
              </>
            : <option value="soon">{t('myShares.soon')}</option>}
        </select>
        {items && <span className="my-shares-count" aria-live="polite">{t('myShares.count', { count: visible.length })}</span>}
      </div>
      {history && <p className="my-shares-retention">{t('myShares.period')}</p>}
      <div className={`my-shares-panel${history ? ' my-shares-history' : ''}`}>
        {error
          ? <div className="my-shares-empty" role="alert">
              <p>{t('myShares.loadError')}</p>
              <button type="button" className="my-shares-button" onClick={reload}>{t('myShares.retry')}</button>
            </div>
          : items === null
            ? <p className="my-shares-empty" role="status">{t('myShares.loading')}</p>
            : visible.length > 0
              ? <ul role="list" aria-label={t('myShares.list')}>
                  {visible.map((item) => (
                    <ShareRow
                      key={`${item.kind}:${item.id}`}
                      item={item}
                      now={now}
                      onCopy={(share, name, opener) => void copy(share, name, opener)}
                      onAction={openDialog}
                    />
                  ))}
                </ul>
              : <p className="my-shares-empty">{t(search || kind || status
                  ? 'myShares.noResults'
                  : history ? 'myShares.emptyHistory' : 'myShares.emptyActive')}</p>}
      </div>
      <p className="my-shares-notice" role="status">
        {notice === 'copied' ? t('fileRequest.copied') : notice ? t(`myShares.${notice}`) : null}
      </p>
      {selection && (
        <ShareDialog
          selection={selectedItem ? { ...selection, item: selectedItem } : selection}
          unavailable={!selectedItem || shareDeadline(selectedItem) <= now}
          now={now}
          onDismiss={closeDialog}
          onComplete={complete}
          onUnavailable={reload}
        />
      )}
    </>
  );
}

export default function MyShares() {
  const { t, i18n } = useTranslation();
  const [params] = useSearchParams();
  const view = params.get('view') === 'history' ? 'history' : 'active';

  function viewLink(nextView: ShareView) {
    const next = new URLSearchParams(params);
    if (nextView !== view) next.delete('status');
    if (nextView === 'history') next.set('view', 'history');
    else next.delete('view');
    return { search: next.toString() };
  }

  return (
    <div className="my-shares-scroll">
      <section className="my-shares" aria-labelledby="my-shares-title" lang={i18n.language}>
        <h1 id="my-shares-title">{t('myShares.title')}</h1>
        <nav className="my-shares-tabs" aria-label={t('myShares.views')}>
          {(['active', 'history'] as const).map((tab) => (
            <Link key={tab} to={viewLink(tab)} aria-current={tab === view ? 'page' : undefined}>
              {t(`myShares.${tab}`)}
            </Link>
          ))}
        </nav>
        <MySharesView key={view} view={view} />
      </section>
    </div>
  );
}
