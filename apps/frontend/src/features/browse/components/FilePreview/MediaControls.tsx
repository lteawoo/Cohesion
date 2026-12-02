import { useEffect, useRef, useState, type RefObject } from 'react';
import { CaretRightOutlined, MutedOutlined, PauseOutlined, SoundOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';

function clock(seconds: number) {
  const total = Math.floor(seconds);
  const minutes = Math.floor(total / 60);
  const parts = minutes >= 60 ? [Math.floor(minutes / 60), minutes % 60] : [minutes];
  return [...parts, total % 60].map((part, i) => i ? String(part).padStart(2, '0') : part).join(':');
}

export default function MediaControls({ player, source }: {
  player: RefObject<HTMLDivElement | null>;
  source: string | number;
}) {
  const { t } = useTranslation();
  const [playing, setPlaying] = useState(false);
  const [position, setPosition] = useState(0);
  const [duration, setDuration] = useState(0);
  const [muted, setMuted] = useState(false);
  const [volume, setVolume] = useState(1);
  const sound = useRef({ muted: false, volume: 1 });
  const media = () => player.current?.querySelector<HTMLMediaElement>('audio, video');
  useEffect(() => {
    const el = player.current?.querySelector<HTMLMediaElement>('audio, video');
    if (!el) return;
    el.volume = sound.current.volume;
    el.muted = sound.current.muted;
    const update = () => {
      setPlaying(!el.paused && !el.ended);
      setPosition(el.currentTime);
      setDuration(Number.isFinite(el.duration) ? el.duration : 0);
    };
    const updateSound = () => {
      sound.current = { muted: el.muted, volume: el.volume };
      setMuted(el.muted);
      setVolume(el.volume);
    };
    const events = ['play', 'pause', 'ended', 'timeupdate', 'durationchange', 'loadedmetadata', 'seeking', 'emptied'];
    for (const event of events) el.addEventListener(event, update);
    el.addEventListener('volumechange', updateSound);
    update();
    return () => {
      for (const event of events) el.removeEventListener(event, update);
      el.removeEventListener('volumechange', updateSound);
    };
  }, [player, source]);
  const playbackLabel = t(playing ? 'filePreview.pauseVideo' : 'filePreview.playVideo');
  const silent = muted || volume === 0;
  const muteLabel = t(silent ? 'filePreview.unmuteVideo' : 'filePreview.muteVideo');
  return <>
    <button className="video-play" type="button" title={playbackLabel} aria-label={playbackLabel} onClick={() => {
      const el = media();
      if (el?.paused) void el.play().catch(() => {});
      else el?.pause();
    }}>{playing ? <PauseOutlined /> : <CaretRightOutlined />}</button>
    <span className="video-time">{clock(position)}<span> / {clock(duration)}</span></span>
    <input className="video-timeline" type="range" aria-label={t('filePreview.seekVideo')} min={0}
      max={duration} step="any" value={Math.min(position, duration)} disabled={!duration}
      aria-valuetext={clock(position)} onChange={event => {
        const el = media();
        if (el) el.currentTime = Number(event.target.value);
      }} />
    <button className="video-mute" type="button" title={muteLabel} aria-label={muteLabel} onClick={() => {
      const el = media();
      if (!el) return;
      if (el.volume === 0) el.volume = 1;
      el.muted = !silent;
    }}>{silent ? <MutedOutlined /> : <SoundOutlined />}</button>
    <input className="video-volume" type="range" aria-label={t('filePreview.videoVolume')}
      min={0} max={1} step={0.01} value={muted ? 0 : volume} onChange={event => {
        const el = media();
        if (!el) return;
        el.volume = Number(event.target.value);
        el.muted = false;
      }} />
  </>;
}
