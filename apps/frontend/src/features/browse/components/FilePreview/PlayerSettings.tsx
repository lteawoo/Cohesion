import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from 'react';
import { FullscreenExitOutlined, FullscreenOutlined, SettingOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';

type Props = {
  player: RefObject<HTMLDivElement | null>;
  open: boolean;
  setOpen: (open: boolean) => void;
  children: ReactNode;
  allowFullscreen?: boolean;
};

export default function PlayerSettings({ player, open, setOpen, children, allowFullscreen = true }: Props) {
  const { t } = useTranslation();
  const id = useId();
  const actions = useRef<HTMLDivElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const [full, setFull] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const fullscreen = full || expanded;

  useEffect(() => {
    if (!allowFullscreen) return;
    const sync = () => setFull(!!player.current && document.fullscreenElement === player.current);
    document.addEventListener('fullscreenchange', sync);
    return () => document.removeEventListener('fullscreenchange', sync);
  }, [allowFullscreen, player]);

  useEffect(() => {
    const node = player.current;
    if (!expanded || !node) return;
    node.classList.add('player-expanded');
    return () => node.classList.remove('player-expanded');
  }, [expanded, player]);

  useEffect(() => {
    if (!open) return;
    panel.current?.querySelector('select')?.focus({ preventScroll: true });
    const outside = (event: PointerEvent) => {
      if (event.target instanceof Node && !actions.current?.contains(event.target)) setOpen(false);
    };
    document.addEventListener('pointerdown', outside);
    return () => document.removeEventListener('pointerdown', outside);
  }, [open, setOpen]);

  useEffect(() => {
    if (!open && !expanded) return;
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      event.stopPropagation();
      if (open) setOpen(false);
      else setExpanded(false);
      trigger.current?.focus({ preventScroll: true });
    };
    document.addEventListener('keydown', escape, true);
    return () => document.removeEventListener('keydown', escape, true);
  }, [open, expanded, setOpen]);

  async function toggleFullscreen() {
    if (expanded) setExpanded(false);
    else if (document.fullscreenElement === player.current) await document.exitFullscreen();
    else if (player.current?.requestFullscreen && document.fullscreenEnabled) {
      try { await player.current.requestFullscreen(); }
      catch { setExpanded(true); }
    } else setExpanded(true);
  }

  return (
    <div className="player-actions" ref={actions}>
      {open && (
        <div className="player-settings" ref={panel} id={id} onKeyDown={event => event.stopPropagation()} role="group" aria-label={t('filePreview.playerSettings')}>
          {children}
        </div>
      )}
      <button type="button" ref={trigger} title={t('filePreview.playerSettings')} aria-label={t('filePreview.playerSettings')}
        aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(!open)}>
        <SettingOutlined />
      </button>
      {allowFullscreen && (
        <button type="button" title={t(fullscreen ? 'filePreview.exitFullscreen' : 'filePreview.fullscreen')}
          aria-label={t(fullscreen ? 'filePreview.exitFullscreen' : 'filePreview.fullscreen')} onClick={() => void toggleFullscreen()}>
          {fullscreen ? <FullscreenExitOutlined /> : <FullscreenOutlined />}
        </button>
      )}
    </div>
  );
}
