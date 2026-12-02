import { Button } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { fetchTextPage, type FilePreviewResult } from '@/api/filePreview';

export default function TextPages({ first }: { first: Extract<FilePreviewResult, { kind: 'text' }> }) {
  const { t } = useTranslation();
  const [history, setHistory] = useState<string[]>([]);
  const [page, setPage] = useState(first);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef<AbortController | null>(null);
  const top = useRef<HTMLPreElement>(null);
  useEffect(() => () => pending.current?.abort(), []);
  const load = async (url: string, back: boolean) => {
    if (pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setLoading(true);
    setError('');
    try {
      const data = await fetchTextPage(url, controller.signal);
      if (controller.signal.aborted) return;
      if (data.kind !== 'text') {
        setError(data.kind);
        return;
      }
      setHistory(back ? history.slice(0, -1) : [...history, url]);
      setPage(data);
      top.current?.scrollIntoView?.({ block: 'start' });
    } catch {
      if (!controller.signal.aborted) setError('error');
    } finally {
      pending.current = null;
      if (!controller.signal.aborted) setLoading(false);
    }
  };
  const previous = () => {
    if (history.length > 1) {
      void load(history[history.length - 2], true);
      return;
    }
    setHistory([]);
    setPage(first);
    setError('');
    top.current?.scrollIntoView?.({ block: 'start' });
  };

  const next = page.next;
  return (
    <>
      <pre ref={top} className="file-preview-text" dir="auto">{page.text}</pre>
      {error && <p role="alert">{t('filePreview.' + error)}</p>}
      {history.length > 0 && (
        <Button disabled={loading} onClick={previous}>{t('filePreview.previousText')}</Button>
      )}
      {next && (
        <Button loading={loading} onClick={() => void load(next, false)}>{t('filePreview.moreText')}</Button>
      )}
    </>
  );
}
