import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { listSubtitles, readSubtitles, type SubtitleFile, type SubtitleTrack } from './subtitles';

export function useVideoSubtitles(videoUrl?: string) {
  const { t, i18n } = useTranslation();
  const [files, setFiles] = useState<SubtitleFile[]>([]);
  const [path, setPath] = useState('');
  const [index, setIndex] = useState(0);
  const [loaded, setLoaded] = useState<{ file: SubtitleFile; tracks: (Pick<SubtitleTrack, 'language' | 'label'> & { src: string })[] }>();
  const [listFailed, setListFailed] = useState(false);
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
      <label>{t('filePreview.subtitles')}{' '}
        <select value={path} onChange={event => {
          setPath(event.target.value);
          setIndex(0);
          setLoaded(undefined);
        }}>
          <option value="">{t('filePreview.subtitlesOff')}</option>
          {files.map(item => <option key={item.path} value={item.path}>{item.language
            ? name(item.language, item.label) + ' (' + item.label + ')' : item.label}</option>)}
        </select>
      </label>
      {tracks && tracks.length > 1 && <label>{t('filePreview.subtitleLanguage')}{' '}
        <select value={index} onChange={event => setIndex(Number(event.target.value))}>
          {tracks.map((track, i) => <option key={i} value={i}>{name(track.language, track.label)}</option>)}
        </select>
      </label>}
      {tracks?.length === 0 && <span role="status">{t('filePreview.subtitleError')}</span>}
    </div>
  );
  return {
    controls: listFailed ? <span role="status">{t('filePreview.subtitleListError')}</span> : controls,
    track: current && <track key={current.src} kind="subtitles" default src={current.src}
      srcLang={current.language || 'und'} label={name(current.language, current.label)}
      onLoad={event => { event.currentTarget.track.mode = 'showing'; }} />,
  };
}
