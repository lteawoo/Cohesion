import type { ChangeEvent, ReactNode } from 'react';
import { Alert, Button, Input, Modal, Space, Spin, Typography, type InputRef } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { externalStorageAPI, storageErrorKey, type GoogleDriveSetup } from './api';

const callbackPath = '/api/external-storage/google/callback';

interface Props {
  children: ReactNode;
  onClose: () => void;
  onConfigured?: (setup: GoogleDriveSetup) => void;
}

export default function GoogleDriveSetupGate({ children, onClose, onConfigured }: Props) {
  const { t } = useTranslation();
  const callbackInput = useRef<InputRef>(null);
  const [setup, setSetup] = useState<GoogleDriveSetup>();
  const [attempt, setAttempt] = useState(0);
  const [callbackURL, setCallbackURL] = useState(() => window.location.origin + callbackPath);
  const [file, setFile] = useState<File>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    let active = true;
    externalStorageAPI.googleSetup().then(
      value => {
        if (active) {
          setSetup(value);
          if (value.status !== 'required') onConfigured?.(value);
        }
      },
      failure => { if (active) setError(storageErrorKey(failure)); },
    );
    return () => { active = false; };
  }, [attempt, onConfigured]);

  function retry() {
    setError(undefined);
    setAttempt(value => value + 1);
  }

  async function save() {
    if (!file || !callbackURL.trim() || pending) return;
    setPending(true);
    setError(undefined);
    try {
      let webClient: unknown;
      try {
        if (file.size > 16 * 1024) throw new Error();
        webClient = JSON.parse(await file.text());
      } catch {
        setError('externalStorage.invalid_google_oauth_file');
        return;
      }
      const saved = await externalStorageAPI.saveGoogleSetup(webClient, callbackURL.trim());
      setFile(undefined);
      setSetup(saved);
      onConfigured?.(saved);
    } catch (failure) {
      setError(storageErrorKey(failure));
    } finally {
      setPending(false);
    }
  }

  async function copyCallback() {
    try {
      await navigator.clipboard.writeText(callbackURL.trim());
      setCopied(true);
    } catch {
      callbackInput.current?.focus({ cursor: 'all' });
    }
  }

  if (setup && setup.status !== 'required') return <>{children}</>;

  return <Modal open centered title={t('externalStorage.googleSetupTitle')}
    onCancel={onClose} onOk={() => void save()} cancelText={t('mainSider.cancel')}
    okText={t('externalStorage.googleSetupContinue')} confirmLoading={pending}
    okButtonProps={{ disabled: !setup || !file || !callbackURL.trim() }}
    cancelButtonProps={{ disabled: pending }} closable={!pending} keyboard={!pending} maskClosable={!pending}>
    <div className="storage-form">
      {!setup && !error && <Space role="status"><Spin size="small" />{t('externalStorage.googleSetupLoading')}</Space>}
      {setup && <>
        <Typography.Text>{t('externalStorage.googleSetupInstructions')}</Typography.Text>
        <a href="https://console.cloud.google.com/auth/clients" target="_blank" rel="noreferrer">
          {t('externalStorage.googleCloudClients')}
        </a>
        <label>
          {t('externalStorage.googleCallbackURL')}
          <Input ref={callbackInput} value={callbackURL} disabled={pending} autoCapitalize="none" spellCheck={false}
            onChange={(event: ChangeEvent<HTMLInputElement>) => { setCallbackURL(event.target.value); setCopied(false); setError(undefined); }} />
        </label>
        <div><Button disabled={!callbackURL.trim()} onClick={() => void copyCallback()}>
          {t(copied ? 'externalStorage.googleCallbackCopied' : 'externalStorage.googleCallbackCopy')}
        </Button></div>
        <label>
          {t('externalStorage.googleOAuthFile')}
          <input type="file" accept=".json,application/json" disabled={pending}
            onChange={event => { setFile(event.target.files?.[0]); setError(undefined); }} />
        </label>
      </>}
      {error && <Alert showIcon type="error" title={t(error)} />}
      {error && (!setup || error === 'externalStorage.google_oauth_already_configured') &&
        <div><Button onClick={retry}>{t('externalStorage.googleSetupRetry')}</Button></div>}
    </div>
  </Modal>;
}
