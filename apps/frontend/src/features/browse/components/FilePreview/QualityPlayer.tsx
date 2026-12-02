import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { MdMusicNote } from 'react-icons/md';
import type { ReactNode } from 'react';
import { useVideoOverlay } from './useVideoOverlay';
import { useSubtitleClearance } from './useSubtitleClearance';
import MediaControls from './MediaControls';
import PlayerSettings from './PlayerSettings';
import { useVideoSubtitles } from './useVideoSubtitles';
import type Hls from 'hls.js';
import { getPlaybackInfo, playbackUrl } from '@/api/playback';
import { apiFetch } from '@/api/client';
import { NativeMediaPreview, type MediaPreviewStatus, type PlayablePreview } from './MediaPreview';
import './AudioPlayer.css';

type Quality = 'original' | number;
type Position = { seconds: number; playing: boolean };

function StreamPlayer({
  url,
  kind,
  start,
  children,
  onStatus,
}: {
  url: string;
  kind: 'audio' | 'video';
  start: Position;
  children?: ReactNode;
  onStatus: PlayablePreview['onStatus'];
}) {
  const ref = useRef<HTMLVideoElement & HTMLAudioElement>(null);
  const { t } = useTranslation();
  const [preparing, setPreparing] = useState(true);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const controller = new AbortController();
    let hls: Hls | undefined;
    let refreshed = false;
    const source = start.seconds > 0 ? url + '&start=' + start.seconds : url;
    const ready = () => {
      if (start.seconds > 0) el.currentTime = start.seconds;
      if (start.playing) void el.play().catch(() => {});
    };
    const failed = () => onStatus({ kind: 'mediaError' });
    el.addEventListener('loadedmetadata', ready, { once: true });
    el.addEventListener('error', failed);
    const attach = async () => {
      if (el.canPlayType('application/vnd.apple.mpegurl')) {
        el.src = source;
        return;
      }
      const { default: HLS } = await import('hls.js');
      if (controller.signal.aborted) return;
      if (!HLS.isSupported()) {
        failed();
        return;
      }
      hls = new HLS({ startPosition: start.seconds, maxBufferLength: 18, maxMaxBufferLength: 24 });
      hls.on(HLS.Events.ERROR, async (_, data) => {
        if (controller.signal.aborted) return;
        if (data.response?.code === 401 && !refreshed) {
          refreshed = true;
          try {
            const status = await apiFetch(url, { method: 'HEAD', signal: controller.signal });
            if (status.ok && !controller.signal.aborted) {
              hls?.loadSource(source);
              hls?.startLoad(el.currentTime);
              return;
            }
          } catch {
            if (controller.signal.aborted) return;
          }
        }
        if (data.response?.code === 403) onStatus({ kind: 'forbidden' });
        else if (data.fatal) failed();
      });
      hls.loadSource(source);
      hls.attachMedia(el);
    };
    void attach().catch(() => {
      if (!controller.signal.aborted) failed();
    });
    return () => {
      controller.abort();
      el.removeEventListener('error', failed);
      el.removeEventListener('loadedmetadata', ready);
      hls?.destroy();
      el.pause();
      el.removeAttribute('src');
      el.load();
    };
  }, [url, onStatus, start]);
  const Element = kind === 'video' ? 'video' : 'audio';
  return (
    <>
      {preparing && <span role="status">{t('filePreview.streamPreparing')}</span>}
      <Element
        ref={ref}
        controlsList={kind === 'video' ? 'nofullscreen noplaybackrate' : undefined}
        playsInline
        preload="auto"
        onCanPlay={() => setPreparing(false)}
        aria-label={t(kind === 'video' ? 'filePreview.videoPlayer' : 'filePreview.audioPlayer')}
      >{children}</Element>
    </>
  );
}

export default function QualityPlayer(props: PlayablePreview & {
  heading?: ReactNode;
  audioTitle?: ReactNode;
  fileActions?: ReactNode;
}) {
  const { kind, url, onStatus, profile } = props;
  const { t } = useTranslation();
  const [menuOpen, setSettingsOpen] = useState(false);

  const [speed, setSpeed] = useState(1);
  const video = kind === 'video';
  const subtitles = useVideoSubtitles(video ? url : undefined);
  const container = useRef<HTMLDivElement>(null);

  const [info, setInfo] = useState(profile);
  const latestInfo = useRef(info);
  useEffect(() => {
    latestInfo.current = info;
  }, [info]);
  const [quality, setQuality] = useState<Quality>(() => {
    if (!profile || (profile.originalMime && document.createElement(kind).canPlayType(profile.originalMime)))
      return 'original';
    return profile.qualities.find((q) => q <= 1080) ?? profile.qualities[0] ?? 'original';
  });
  const visible = useVideoOverlay(container, video, menuOpen, quality);
  useSubtitleClearance(container, video && visible, subtitles.trackKey, quality);
  const [originalFailed, setOriginalFailed] = useState(false);
  const [start, setStart] = useState<Position>({ seconds: 0, playing: false });
  useEffect(() => {
    if (profile || kind !== 'video') return;
    const abort = new AbortController();
    void getPlaybackInfo(url, abort.signal)
      .then((value) => {
        if (!abort.signal.aborted) setInfo(value);
      })
      .catch(() => {});
    return () => abort.abort();
  }, [url, profile, kind]);
  const choose = (value: Quality) => {
    const el = container.current?.querySelector<HTMLMediaElement>('audio, video');
    setStart({ seconds: el?.currentTime || 0, playing: !!el && !el.paused && !el.ended });
    setQuality(value);
  };
  const onNativeStatus = useCallback(
    (status: MediaPreviewStatus) => {
      const current = latestInfo.current;
      if (typeof status !== 'string' && status.kind === 'mediaError' && current?.qualities.length) {
        const el = container.current?.querySelector<HTMLMediaElement>('audio, video');
        setStart({ seconds: el?.currentTime || 0, playing: false });
        setOriginalFailed(true);
        setQuality(current.qualities.find((q) => q <= 1080) ?? current.qualities[0]);
        onStatus('ready');
      } else onStatus(status);
    },
    [onStatus],
  );
  const original =
    !originalFailed &&
    (!profile || !!(profile.originalMime && document.createElement(kind).canPlayType(profile.originalMime)));
  const unavailable = profile && !original && !profile.qualities.length;
  const audioIntro = !video && (
    <div className="audio-intro">
      <MdMusicNote aria-hidden="true" />
      {props.audioTitle}
      {unavailable && <p role="status">{t('filePreview.toolsUnavailable')}</p>}
    </div>
  );
  if (unavailable) {
    return video
      ? <>{props.heading}<p role="status">{t('filePreview.toolsUnavailable')}</p></>
      : <div className="media-quality-player audio-player">{props.heading}{audioIntro}</div>;
  }
  const player = (
    <div
      ref={container}
      className={`media-quality-player ${video ? 'theater-player' : 'audio-player'}`}
      data-controls-visible={visible}
      onContextMenu={event => {
        if (kind !== 'video' || !(event.target instanceof HTMLVideoElement)) return;
        event.preventDefault();
        setSettingsOpen(true);
      }}
      onLoadedMetadata={(event) => {
        const el = event.target as HTMLMediaElement;
        el.playbackRate = speed;
        if (el instanceof HTMLVideoElement && el.videoHeight)
          container.current?.style.setProperty('--video-aspect', String(el.videoWidth / el.videoHeight));
        if (quality !== 'original') return;
        if (start.seconds > 0) el.currentTime = start.seconds;
        if (start.playing) void el.play().catch(() => {});
      }}
    >
      {props.heading}
      {audioIntro}
      {quality === 'original' ? (
        <NativeMediaPreview
          {...props}
          url={profile ? playbackUrl(url, profile, 'original') : url}
          onStatus={onNativeStatus}
        >{subtitles.track}</NativeMediaPreview>
      ) : (
        info && (
          <div className="file-preview-media">
            <StreamPlayer
              key={quality}
              kind={kind}
              start={start}
              url={playbackUrl(url, info, quality)}
              onStatus={onStatus}
            >{subtitles.track}</StreamPlayer>
          </div>
        )
      )}
      <div className="video-controls">
        <MediaControls player={container} source={quality} />
        {subtitles.controls}
        <PlayerSettings player={container} open={menuOpen} setOpen={setSettingsOpen} allowFullscreen={video}>
          {video && info && (original ? info.qualities.some(q => q < info.edge) : info.qualities.length > 1) && (
            <label>
              {t('filePreview.quality')}{' '}
              <select
                value={quality}
                onChange={(event) =>
                  choose(event.target.value === 'original' ? 'original' : Number(event.target.value))
                }
              >
                {original && <option value="original">
                  {t('filePreview.original')} ({info.edge}p)
                </option>}
                {info.qualities
                  .filter((q) => !original || q < info.edge)
                  .map((q) => (
                    <option key={q} value={q}>
                      {q}p{q === info.edge && ' · ' + t('filePreview.compatible')}
                    </option>
                  ))}
              </select>
            </label>
          )}
          <label>{t('filePreview.playbackSpeed')}
            <select value={speed} onChange={event => {
              const rate = Number(event.target.value);
              const media = container.current?.querySelector<HTMLMediaElement>('audio, video');
              if (media) media.playbackRate = rate;
              setSpeed(rate);
            }}>
              {[0.75, 1, 1.25, 1.5, 2].map(rate => <option key={rate} value={rate}>{rate}×</option>)}
            </select>
          </label>
          {props.fileActions}
        </PlayerSettings>
      </div>
    </div>
  );
  return kind === 'video' ? <div className="video-stage">{player}</div> : player;
}
