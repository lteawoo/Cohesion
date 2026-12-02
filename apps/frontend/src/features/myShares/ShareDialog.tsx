import { useEffect, useId, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/api/error';
import { changeMyShare } from './api';
import type { MyShare, ShareChange } from './api';
import { dateTimeInputValue, minuteMs, readFutureExpiration, shareDeadline } from './shareTime';

export type ShareDialogAction = 'manage' | 'edit' | 'end' | 'remove' | 'copy';
export interface ShareDialogSelection {
  item: MyShare;
  name: string;
  action: ShareDialogAction;
  address?: string;
}

interface ShareDialogProps {
  selection: ShareDialogSelection;
  unavailable: boolean;
  now: number;
  onDismiss: (restoreOpener?: boolean) => void;
  onComplete: (item: MyShare, change: ShareChange) => void;
  onUnavailable: () => void;
}

export default function ShareDialog({ selection, unavailable, now, onDismiss, onComplete, onUnavailable }: ShareDialogProps) {
  const { t } = useTranslation();
  const { item, name, address } = selection;
  const [action, setAction] = useState(selection.action);
  const [expiry, setExpiry] = useState(() => 'expires' in item ? dateTimeInputValue(new Date(item.expires * 1000)) : '');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<'invalidExpiry' | 'unavailable' | 'actionError' | null>(null);
  const isUnavailable = unavailable || error === 'unavailable';
  const dialogRef = useRef<HTMLDialogElement>(null);
  const initialFocus = useRef<HTMLElement | null>(null);
  const titleId = useId();
  const descriptionId = useId();
  const pickerId = useId();
  const zoneId = useId();

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    dialog.showModal();
    return () => dialog.close();
  }, []);

  useEffect(() => {
    if (!pending) initialFocus.current?.focus();
  }, [action, isUnavailable, pending]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending || isUnavailable || action === 'manage' || action === 'copy') return;

    const now = Date.now();
    if (shareDeadline(item) <= now) {
      setError('unavailable');
      onUnavailable();
      return;
    }
    let change: ShareChange;
    if (action === 'edit' && 'expires' in item) {
      const expires = readFutureExpiration(expiry, item.expires, now);
      if (expires === null) {
        setError('invalidExpiry');
        initialFocus.current?.focus();
        return;
      }
      change = { type: 'edit', expires };
    } else if (action === 'end' || action === 'remove') {
      change = { type: action };
    } else {
      return;
    }

    setPending(true);
    setError(null);
    try {
      await changeMyShare(item, change);
      onComplete(item, change);
      onDismiss(change.type === 'edit');
    } catch (failure) {
      if (failure instanceof ApiError && (failure.status === 404 || failure.status === 403)) {
        setError('unavailable');
        onUnavailable();
      } else if (failure instanceof ApiError && failure.status === 400 && action === 'edit') {
        setError('invalidExpiry');
        initialFocus.current?.focus();
      } else {
        setError('actionError');
      }
    } finally {
      setPending(false);
    }
  }

  const titles = {
    manage: t('myShares.manage'),
    edit: t('myShares.edit'),
    end: t('myShares.endTitle'),
    remove: t('myShares.removeTitle'),
    copy: t('myShares.copyNamed', { name }),
  };
  const descriptions = {
    manage: name,
    edit: t('myShares.editHint', { name }),
    end: t(item.kind === 'download' ? 'myShares.endDownload' : 'myShares.endRequest', { name }),
    remove: t('myShares.removeHint', { name }),
    copy: t('fileRequest.copyHint'),
  };
  const manageOptions = action === 'manage' && !isUnavailable;
  const onlyDismiss = isUnavailable || manageOptions || action === 'copy';

  return (
    <dialog
      className="my-shares-dialog"
      ref={dialogRef}
      aria-labelledby={titleId}
      aria-describedby={descriptionId}
      onCancel={(event) => {
        event.preventDefault();
        if (!pending) onDismiss();
      }}
    >
      <form noValidate aria-busy={pending} onSubmit={(event) => void submit(event)}>
        <h2 id={titleId}>{titles[action]}</h2>
        <p id={descriptionId} role={isUnavailable ? 'alert' : undefined}>
          {isUnavailable ? t('myShares.unavailable') : descriptions[action]}
        </p>
        {manageOptions && (
          <div className="my-shares-dialog-options">
            <button
              className="my-shares-button"
              type="button"
              ref={(node) => { initialFocus.current = node; }}
              onClick={() => setAction('edit')}
            >
              {t('myShares.edit')}
            </button>
            <button className="my-shares-button my-shares-danger" type="button" onClick={() => setAction('end')}>
              {t('myShares.end')}
            </button>
          </div>
        )}
        {action === 'edit' && !isUnavailable && (
          <div className="my-shares-dialog-field">
            <label htmlFor={pickerId}>{t('myShares.expiry')}</label>
            <input
              id={pickerId}
              type="datetime-local"
              value={expiry}
              min={dateTimeInputValue(new Date(Math.ceil(now / minuteMs) * minuteMs))}
              ref={(node) => { initialFocus.current = node; }}
              aria-describedby={zoneId}
              aria-invalid={error === 'invalidExpiry'}
              onChange={(event) => {
                setExpiry(event.target.value);
                setError(null);
              }}
              required
              readOnly={pending}
            />
            <small id={zoneId}>{t('myShares.expiryZone', { zone: Intl.DateTimeFormat().resolvedOptions().timeZone })}</small>
          </div>
        )}
        {action === 'copy' && !isUnavailable && (
          <div className="my-shares-dialog-field">
            <input
              aria-label={t(item.kind === 'download' ? 'downloadLink.address' : 'fileRequest.link')}
              value={address}
              ref={(node) => { initialFocus.current = node; }}
              onFocus={(event) => event.currentTarget.select()}
              readOnly
            />
          </div>
        )}
        {error && !isUnavailable && <p role="alert" className="my-shares-danger">{t(`myShares.${error}`)}</p>}
        <footer>
          <button
            className="my-shares-button"
            type="button"
            ref={isUnavailable || action === 'end' || action === 'remove' ? (node) => { initialFocus.current = node; } : undefined}
            onClick={() => onDismiss()}
            disabled={pending}
          >
            {t(onlyDismiss ? 'myShares.close' : 'myShares.cancel')}
          </button>
          {!onlyDismiss && (
            <button
              className={`my-shares-button ${action === 'edit' ? 'my-shares-primary' : 'my-shares-danger'}`}
              type="submit"
              disabled={pending}
            >
              {t(action === 'edit' ? 'myShares.save' : `myShares.${action}`)}
            </button>
          )}
        </footer>
      </form>
    </dialog>
  );
}
