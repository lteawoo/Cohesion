import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { listSubtitles, readSubtitles, type SubtitleFile, type SubtitleTrack } from './subtitles';

export function useVideoSubtitles(videoUrl: string | undefined, inspectLanguages: boolean, shortcut: boolean) {
  const { t, i18n } = useTranslation();
  const [files, setFiles] = useState<SubtitleFile[]>([]);
  const [path, setPath] = useState('');
  const [index, setIndex] = useState(0);
  const [loaded, setLoaded] = useState<{ file: SubtitleFile; tracks: (Pick<SubtitleTrack, 'language' | 'label'> & { src: string })[] }>();
  const [listFailed, setListFailed] = useState(false);
  const [languages, setLanguages] = useState<Record<string, Pick<SubtitleTrack, 'language' | 'label'>[]>>({});
  useEffect(() => {
    if (!videoUrl || !inspectLanguages) return;
    const abort = new AbortController();
    async function inspect(url: string) {
      for (const item of files.filter(item => /\.(smi|sami)$/i.test(item.path))) {
        try {
          const tracks = await readSubtitles(url, item, abort.signal);
          if (abort.signal.aborted) return;
          setLanguages(previous => ({ ...previous, [item.path]: tracks.map(({ language, label }) => ({ language, label })) }));
        } catch {
          if (abort.signal.aborted) return;
        }
      }
    }
    void inspect(videoUrl);
    return () => abort.abort();
  }, [files, inspectLanguages, videoUrl]);
  const file = files.find(item => item.path === path);
  useEffect(() => {
    if (!videoUrl) return;
    const abort = new AbortController();
    void listSubtitles(videoUrl, abort.signal).then(items => {
      if (!abort.signal.aborted) setFiles(items);
    }).catch(() => { if (!abort.signal.aborted) setListFailed(true); });
    return () => abort.abort();
  }, [videoUrl]);

  useEffect(() => {
    if (!videoUrl || !file) return;
    const abort = new AbortController();
    const urls: string[] = [];
    void readSubtitles(videoUrl, file, abort.signal).then(result => {
      if (abort.signal.aborted) return;
      const tracks = result.map(track => {
        const src = URL.createObjectURL(new Blob([track.vtt], { type: 'text/vtt' }));
        urls.push(src);
        return { label: track.label, language: track.language, src };
      });
      setLoaded({ file, tracks });
    }).catch(() => { if (!abort.signal.aborted) setLoaded({ file, tracks: [] }); });
    return () => {
      abort.abort();
      urls.forEach(url => URL.revokeObjectURL(url));
    };
  }, [file, videoUrl]);
  const tracks = file && loaded?.file === file ? loaded.tracks : undefined;
  const current = tracks?.[index];
  const names = new Intl.DisplayNames([i18n?.resolvedLanguage || 'ko'], { type: 'language' });
  const name = (language: string, fallback: string) => {
    if (!language) return fallback;
    try { return names.of(language) || fallback; } catch { return fallback; }
  };
  const controls = files.length > 0 && (
    <div className="subtitle-controls">
      <label>{shortcut ? <span className="caption-icon" aria-hidden="true">CC</span> : t('filePreview.subtitles')}{' '}
        <select aria-label={t('filePreview.subtitles')} title={t('filePreview.subtitles')} value={path ? JSON.stringify([path, index]) : ''} onChange={event => {
          const [nextPath, nextIndex]: [string, number] = event.target.value ? JSON.parse(event.target.value) : ['', 0];
          if (nextPath !== path) setLoaded(undefined);
          setPath(nextPath);
          setIndex(nextIndex);
        }}>
          <option value="">{t('filePreview.subtitlesOff')}</option>
          {files.flatMap(item => {
            const choices = (item === file ? tracks : undefined) ?? languages[item.path];
            return (choices?.length ? choices : [item]).map((choice, i) => (
              <option key={JSON.stringify([item.path, i])} value={JSON.stringify([item.path, i])}>
                {choice.language || choice.label !== item.label
                  ? name(choice.language, choice.label) + ' · ' + item.label : item.label}
              </option>
            ));
          })}
        </select>
      </label>
      {tracks?.length === 0 && <span role="status">{t('filePreview.subtitleError')}</span>}
    </div>
  );
  return {
    controls: listFailed ? <span role="status">{t('filePreview.subtitleListError')}</span> : controls,
    trackKey: current?.src,
    track: current && <track key={current.src} kind="subtitles" default src={current.src}
      srcLang={current.language || 'und'} label={name(current.language, current.label)}
      onLoad={event => { event.currentTarget.track.mode = 'showing'; }} />,
  };
}
