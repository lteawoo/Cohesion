import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  isSamiSubtitle, listSubtitles, orderSubtitleChoices, readSubtitles,
  type SubtitleChoice, type SubtitleFile, type SubtitleTrack,
} from './subtitles';

type SamiTracks = ReadonlyMap<string, SubtitleTrack[]>;
type SubtitleSource = {
  matching: SubtitleFile[];
  others: SubtitleFile[];
  read: (file: SubtitleFile) => Promise<SubtitleTrack[]>;
  sami: Promise<SamiTracks>;
};

type LoadedTrack = { choice: SubtitleChoice; tracks: SubtitleTrack[]; src: string };

async function inspectSami(files: SubtitleFile[], read: SubtitleSource['read'], signal: AbortSignal) {
  const tracks = new Map<string, SubtitleTrack[]>();
  for (const file of files.filter(isSamiSubtitle)) {
    if (signal.aborted) break;
    tracks.set(file.path, await read(file).catch(() => []));
  }
  return tracks;
}

async function* automaticChoices(source: SubtitleSource) {
  const preferences = navigator.languages.length ? navigator.languages : [navigator.language];
  const known = orderSubtitleChoices(source.matching.filter(file => !isSamiSubtitle(file)), undefined, preferences);
  const exact = known.filter(choice => choice.rank === 0);
  yield* exact;

  const tried = new Set(exact.map(choice => choice.file));
  const choices = orderSubtitleChoices(source.matching, await source.sami, preferences);
  yield* choices.filter(choice => !tried.has(choice.file));
}

export function useVideoSubtitles(videoUrl: string | undefined) {
  const { t, i18n } = useTranslation();
  const [listing, setListing] = useState<{ url: string; source?: SubtitleSource }>();
  const [inspection, setInspection] = useState<{ source: SubtitleSource; tracks: SamiTracks }>();
  const [manual, setManual] = useState<{ source: SubtitleSource; choice: SubtitleChoice | null }>();
  const [resolved, setResolved] = useState<{ source: SubtitleSource; requested?: SubtitleChoice; loaded?: LoadedTrack }>();
  if (listing && listing.url !== videoUrl) setListing(undefined);

  const currentListing = listing?.url === videoUrl ? listing : undefined;
  const source = currentListing?.source;
  const requested = manual?.source === source ? manual?.choice : undefined;
  const sami = inspection?.source === source ? inspection?.tracks : undefined;

  useEffect(() => {
    if (!videoUrl) return;
    const abort = new AbortController();
    const reads = new Map<string, Promise<SubtitleTrack[]>>();
    const read: SubtitleSource['read'] = file => {
      const existing = reads.get(file.path);
      if (existing) return existing;
      const pending = readSubtitles(videoUrl, file, abort.signal).catch(error => {
        reads.delete(file.path);
        throw error;
      });
      reads.set(file.path, pending);
      return pending;
    };
    void listSubtitles(videoUrl, abort.signal).then(listing => {
      if (abort.signal.aborted) return;
      const source = { ...listing, read, sami: inspectSami(listing.matching, read, abort.signal) };
      setListing({ url: videoUrl, source });
      void source.sami.then(tracks => {
        if (!abort.signal.aborted) setInspection({ source, tracks });
      });
    }).catch(() => { if (!abort.signal.aborted) setListing({ url: videoUrl }); });
    return () => abort.abort();
  }, [videoUrl]);

  useEffect(() => {
    if (!source || requested === null || (!requested && !source.matching.length)) return;
    let active = true;
    let src: string | undefined;
    const choices = requested ? [requested] : automaticChoices(source);

    async function select(source: SubtitleSource) {
      for await (const choice of choices) {
        if (!active) return;
        const tracks = await source.read(choice.file).catch(() => []);
        if (!active) return;
        const track = tracks[choice.index];
        if (!track) continue;
        src = URL.createObjectURL(new Blob([track.vtt], { type: 'text/vtt' }));
        setResolved({ source, requested: requested ?? undefined, loaded: { choice, tracks, src } });
        return;
      }
      if (active) setResolved({ source, requested: requested ?? undefined });
    }

    void select(source);
    return () => {
      active = false;
      if (src) URL.revokeObjectURL(src);
    };
  }, [source, requested]);

  const result = resolved?.source === source && resolved?.requested === requested ? resolved : undefined;
  const loaded = result?.loaded;
  const choice = requested ?? loaded?.choice;
  const current = loaded?.tracks[loaded.choice.index];
  const automaticPending = !!source?.matching.length && requested === undefined && !result;
  const names = new Intl.DisplayNames([i18n?.resolvedLanguage || 'ko'], { type: 'language' });
  const name = (language: string, fallback: string) => {
    if (!language) return fallback;
    try { return names.of(language) || fallback; } catch { return fallback; }
  };
  function options(item: SubtitleFile) {
    const tracks = (loaded?.choice.file === item ? loaded.tracks : undefined) ?? sami?.get(item.path);
    return (tracks?.length ? tracks : [item]).map((track, index) => {
      const value = JSON.stringify([item.path, index]);
      const label = track.language || track.label !== item.label
        ? name(track.language, track.label) + ' · ' + item.label : item.label;
      return <option key={value} value={value}>{label}</option>;
    });
  }
  const controls = source && (source.matching.length + source.others.length > 0) && (
    <div className="subtitle-controls">
      <label><span className="caption-icon" aria-hidden="true">CC</span>{' '}
        <select aria-label={t('filePreview.subtitles')} title={t('filePreview.subtitles')} value={choice ? JSON.stringify([choice.file.path, choice.index]) : automaticPending ? 'loading' : ''} onChange={event => {
          if (!event.target.value) {
            setManual({ source, choice: null });
            return;
          }
          const [path, index]: [string, number] = JSON.parse(event.target.value);
          const file = source.matching.find(item => item.path === path) ?? source.others.find(item => item.path === path);
          if (file) setManual({ source, choice: { file, index } });
        }}>
          {automaticPending && <option value="loading" disabled>{t('filePreview.subtitleLoading')}</option>}
          <option value="">{t('filePreview.subtitlesOff')}</option>
          {source.matching.map(options)}
          {source.others.length > 0 && <optgroup label={t('filePreview.otherFolderSubtitles')}>
            {source.others.map(options)}
          </optgroup>}
        </select>
      </label>
      {result && !loaded && <span role="status">{t('filePreview.subtitleError')}</span>}
    </div>
  );
  return {
    controls: currentListing && !source ? <span role="status">{t('filePreview.subtitleListError')}</span> : controls,
    trackKey: loaded?.src,
    track: loaded && current && <track key={loaded.src} kind="subtitles" default src={loaded.src}
      srcLang={current.language || 'und'} label={name(current.language, current.label)}
      onLoad={event => { event.currentTarget.track.mode = 'showing'; }} />,
  };
}
