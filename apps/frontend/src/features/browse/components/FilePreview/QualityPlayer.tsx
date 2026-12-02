import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { ReactNode } from 'react';
import { useMobileVideoOverlay } from './useMobileVideoOverlay';
import { useSubtitleClearance } from './useSubtitleClearance';
import VideoControls from './VideoControls';
import PlayerSettings from './PlayerSettings';
import { useVideoSubtitles } from './useVideoSubtitles';
import type Hls from 'hls.js';
import { getPlaybackInfo, playbackUrl } from '@/api/playback';
import { apiFetch } from '@/api/client';
import { NativeMediaPreview, type MediaPreviewStatus, type PlayablePreview } from './MediaPreview';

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
        controls={kind === 'audio'}
        controlsList={kind === 'video' ? 'nofullscreen noplaybackrate' : undefined}
        playsInline
        preload="auto"
        onCanPlay={() => setPreparing(false)}
        aria-label={t(kind === 'video' ? 'filePreview.videoPlayer' : 'filePreview.audioPlayer')}
      >{children}</Element>
    </>
  );
}

export default function QualityPlayer(props: PlayablePreview & { mobile: boolean }) {
  const { kind, url, onStatus, profile } = props;
  const { t } = useTranslation();
  const [menuOpen, setMenuOpen] = useState(false);
  const [inspectLanguages, setInspectLanguages] = useState(false);
  const [speed, setSpeed] = useState(1);
  const setSettingsOpen = useCallback((open: boolean) => {
    setMenuOpen(open);
    if (open) setInspectLanguages(true);
  }, []);
  const mobile = props.mobile && kind === 'video';
  const subtitles = useVideoSubtitles(kind === 'video' ? url : undefined, inspectLanguages || mobile, mobile);
  const container = useRef<HTMLDivElement>(null);
  const dismissingSettings = useRef(false);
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
  const visible = useMobileVideoOverlay(container, mobile, menuOpen, quality);
  useSubtitleClearance(container, mobile && visible, subtitles.trackKey, quality);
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
    const el = container.current?.querySelector('video,audio') as HTMLMediaElement | null;
    setStart({ seconds: el?.currentTime || 0, playing: !!el && !el.paused && !el.ended });
    setQuality(value);
  };
  const onNativeStatus = useCallback(
    (status: MediaPreviewStatus) => {
      const current = latestInfo.current;
      if (typeof status !== 'string' && status.kind === 'mediaError' && current?.qualities.length) {
        const el = container.current?.querySelector('video,audio') as HTMLMediaElement | null;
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
  if (profile && !original && !profile.qualities.length)
    return <p role="status">{t('filePreview.toolsUnavailable')}</p>;
  const player = (
    <div
      ref={container}
      className={mobile ? "media-quality-player mobile-video" : "media-quality-player"}
      data-controls-visible={visible}
      onPointerDownCapture={event => {
        dismissingSettings.current = event.button === 0 && menuOpen;
      }}
      onClick={event => {
        if (mobile || !(event.target instanceof HTMLVideoElement) || menuOpen || dismissingSettings.current) return;
        if (event.target.paused) void event.target.play().catch(() => {});
        else event.target.pause();
      }}
      onContextMenu={event => {
        if (kind !== 'video' || !(event.target instanceof HTMLVideoElement)) return;
        event.preventDefault();
        setSettingsOpen(true);
      }}
      onLoadedMetadata={(event) => {
        const el = event.target as HTMLMediaElement;
        if (el instanceof HTMLVideoElement) {
          el.playbackRate = speed;
          if (el.videoHeight) container.current?.style.setProperty('--video-aspect', String(el.videoWidth / el.videoHeight));
        }
        if (quality !== 'original') return;
        if (start.seconds > 0) el.currentTime = start.seconds;
        if (start.playing) void el.play().catch(() => {});
      }}
    >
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
      {kind === 'video' && (
        <div className="video-controls">
          <VideoControls player={container} source={quality} />
          {mobile && subtitles.controls}
          <PlayerSettings player={container} open={menuOpen} setOpen={setSettingsOpen}>
            {info && (original ? info.qualities.some(q => q < info.edge) : info.qualities.length > 1) && (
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
            {!mobile && subtitles.controls}
            <label>{t('filePreview.playbackSpeed')}
              <select value={speed} onChange={event => {
                const rate = Number(event.target.value);
                const media = container.current?.querySelector('video');
                if (media) media.playbackRate = rate;
                setSpeed(rate);
              }}>
                {[0.75, 1, 1.25, 1.5, 2].map(rate => <option key={rate} value={rate}>{rate}×</option>)}
              </select>
            </label>
          </PlayerSettings>
        </div>
      )}
    </div>
  );
  return kind === 'video' ? <div className="video-stage">{player}</div> : player;
}
