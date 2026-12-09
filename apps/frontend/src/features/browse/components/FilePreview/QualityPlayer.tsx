import { useCallback, useEffect, useRef, useState } from 'react';
import { LoadingOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import { MdMusicNote } from 'react-icons/md';
import type { ReactNode } from 'react';
import { useVideoProgress } from './useVideoProgress';
import { useVideoOverlay } from './useVideoOverlay';
import { useSubtitleClearance } from './useSubtitleClearance';
import MediaControls from './MediaControls';
import PlayerSettings from './PlayerSettings';
import { useVideoSubtitles } from './useVideoSubtitles';
import type Hls from 'hls.js';
import { getPlaybackInfo, playbackUrl } from '@/api/playback';
import { apiFetch } from '@/api/client';
import { NativeMediaPreview, type MediaPreviewStatus, type PlayablePreview, type PlaybackStart } from './MediaPreview';
import './AudioPlayer.css';

type Quality = 'original' | 'source' | number;

function fallbackQuality(info: NonNullable<PlayablePreview['profile']>) {
  return info.qualities.find(q => q <= 1080) ?? info.qualities[0];
}

function StreamPlayer({
  url,
  kind,
  start,
  children,
  onStatus,
}: {
  url: string;
  kind: 'audio' | 'video';
  start: PlaybackStart;
  children?: ReactNode;
  onStatus: PlayablePreview['onStatus'];
}) {
  const ref = useRef<HTMLVideoElement & HTMLAudioElement>(null);
  const { t } = useTranslation();
  const [preparing, setPreparing] = useState(true);
  const [buffering, setBuffering] = useState(false);
  const readyToPlay = () => {
    setPreparing(false);
    setBuffering(false);
  };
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
      <Element
        ref={ref}
        controlsList={kind === 'video' ? 'nofullscreen noplaybackrate' : undefined}
        playsInline
        preload="auto"
        onCanPlay={readyToPlay}
        onPlaying={readyToPlay}
        onWaiting={event => { if (!event.currentTarget.paused) setBuffering(true); }}
        onPause={() => setBuffering(false)}
        onEnded={() => setBuffering(false)}
        aria-label={t(kind === 'video' ? 'filePreview.videoPlayer' : 'filePreview.audioPlayer')}
      >{children}</Element>
      {(preparing || buffering) && (
        <span className="stream-buffering" role="status" aria-label={t('filePreview.buffering')}>
          <LoadingOutlined aria-hidden />
        </span>
      )}
    </>
  );
}

export default function QualityPlayer(props: PlayablePreview & {
  resumeSeconds?: number;
  onVideoProgress?: (seconds: number, duration: number) => void;
  heading?: ReactNode;
  onOpened?: () => void;
  audioTitle?: ReactNode;
  artwork?: ReactNode;
  fileActions?: ReactNode;
}) {
  const { kind, url, onStatus, profile } = props;
  const { t } = useTranslation();
  const [menuOpen, setSettingsOpen] = useState(false);

  const [speed, setSpeed] = useState(1);
  const video = kind === 'video';
  const subtitles = useVideoSubtitles(video ? url : undefined);
  const container = useRef<HTMLDivElement>(null);

  const initialSeconds = video ? props.resumeSeconds || 0 : 0;
  const [showRestart, setShowRestart] = useState(initialSeconds > 0);
  useVideoProgress(container, initialSeconds, props.onVideoProgress);
  const [info, setInfo] = useState(profile);
  const latestInfo = useRef(info);
  const pendingInfo = useRef<Promise<typeof info> | undefined>(undefined);
  useEffect(() => {
    latestInfo.current = info;
  }, [info]);
  const [quality, setQuality] = useState<Quality>(() => {
    if (!profile || (profile.originalMime && document.createElement(kind).canPlayType(profile.originalMime)))
      return 'original';
    return profile.compatible ? 'source' : fallbackQuality(profile) ?? 'original';
  });
  const visible = useVideoOverlay(container, video, menuOpen, quality);
  useSubtitleClearance(container, video && visible, subtitles.trackKey, quality);
  const [originalFailed, setOriginalFailed] = useState(false);
  const [sourceFailed, setSourceFailed] = useState(false);
  const [start, setStart] = useState<PlaybackStart>({ seconds: initialSeconds, playing: false });
  useEffect(() => {
    if (profile || kind !== 'video') return;
    const abort = new AbortController();
    pendingInfo.current = getPlaybackInfo(url, abort.signal)
      .then((value) => {
        if (abort.signal.aborted) return undefined;
        setInfo(value);
        return value;
      })
      .catch(() => undefined);
    return () => { abort.abort(); pendingInfo.current = undefined; };
  }, [url, profile, kind]);
  const choose = (value: Quality) => {
    const el = container.current?.querySelector<HTMLMediaElement>('audio, video');
    setStart({ seconds: el?.currentTime || (el?.readyState ? 0 : start.seconds), playing: !!el && !el.paused && !el.ended });
    setQuality(value);
  };
  const onNativeStatus = useCallback(
    (status: MediaPreviewStatus) => {
      if (typeof status === 'string' || status.kind !== 'mediaError') {
        onStatus(status);
        return;
      }
      const el = container.current?.querySelector<HTMLMediaElement>('audio, video');
      const position = { seconds: el?.currentTime || (el?.readyState ? 0 : start.seconds), playing: !!el && !el.paused && !el.ended };
      // A native decoder can fail before the parallel codec probe completes.
      const recover = (current: typeof info) => {
        if (!el || !container.current?.contains(el)) return;
        if (!current || (!current.compatible && !current.qualities.length)) {
          onStatus(status);
          return;
        }
        setStart(position);
        setOriginalFailed(true);
        setQuality(current.compatible ? 'source' : fallbackQuality(current));
        onStatus('ready');
      };
      if (!latestInfo.current && pendingInfo.current) void pendingInfo.current.then(recover);
      else recover(latestInfo.current);
    },
    [onStatus, start.seconds],
  );
  const onStreamStatus = useCallback((status: MediaPreviewStatus) => {
    const current = latestInfo.current;
    if (typeof status !== 'string' && status.kind === 'mediaError' && quality === 'source' && current?.qualities.length) {
      const el = container.current?.querySelector('video');
      setStart({ seconds: el?.currentTime || start.seconds, playing: !!el && !el.paused && !el.ended });
      setSourceFailed(true);
      setQuality(fallbackQuality(current));
      return;
    }
    onStatus(status);
  }, [onStatus, quality, start.seconds]);
  const original =
    !originalFailed &&
    (!profile || !!(profile.originalMime && document.createElement(kind).canPlayType(profile.originalMime)));
  const sourceAvailable = !!info?.compatible && !sourceFailed;
  const resolutions = info?.qualities.filter(q => (!original && !sourceAvailable) || q < info.edge) ?? [];
  const audioIntro = !video && (
    <div className="audio-intro">
      {props.artwork ?? <MdMusicNote aria-hidden="true" />}
      {props.audioTitle}
    </div>
  );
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
      onLoadedData={props.onOpened}
      onPlaying={() => { setShowRestart(false); props.onOpened?.(); }}
      onLoadedMetadata={(event) => {
        const el = event.target as HTMLMediaElement;
        el.playbackRate = speed;
        if (el instanceof HTMLVideoElement && el.videoHeight)
          container.current?.style.setProperty('--video-aspect', String(el.videoWidth / el.videoHeight));
      }}
    >
      {props.heading}
      {showRestart && <button type="button" className="video-start-over" onClick={() => {
        const el = container.current?.querySelector('video');
        if (!el || el.readyState < HTMLMediaElement.HAVE_METADATA) return;
        el.currentTime = 0;
        setShowRestart(false);
        void el.play().catch(() => {});
      }}>{t('filePreview.startOver')}</button>}
      {audioIntro}
      {quality === 'original' ? (
        <NativeMediaPreview
          {...props}
          url={profile ? playbackUrl(url, profile, 'original') : url}
          start={start}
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
              onStatus={onStreamStatus}
            >{subtitles.track}</StreamPlayer>
          </div>
        )
      )}
      <div className="video-controls">
        <MediaControls player={container} source={quality} />
        {subtitles.controls}
        <PlayerSettings player={container} open={menuOpen} setOpen={setSettingsOpen} allowFullscreen={video}>
          {video && info && Number(original) + Number(sourceAvailable) + resolutions.length > 1 && (
            <label>
              {t('filePreview.quality')}{' '}
              <select
                value={quality}
                onChange={(event) =>
                  choose(event.target.value === 'original' || event.target.value === 'source' ? event.target.value : Number(event.target.value))
                }
              >
                {original && <option value="original">
                  {t('filePreview.original')} ({info.edge}p)
                </option>}
                {sourceAvailable && <option value="source">{t('filePreview.sourceResolution')} ({info.edge}p)</option>}
                {resolutions.map((q) => (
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
