import { useEffect, useRef } from 'react';
import { externalStorageAPI } from './api';

export function useGoogleAuthorization() {
  const active = useRef<{ canceled: boolean; popup: Window } | null>(null);

  useEffect(() => () => {
    if (active.current) {
      active.current.canceled = true;
      active.current.popup.close();
    }
  }, []);

  return async (data: { name?: string; connectionId?: number }): Promise<string> => {
    const popup = window.open('about:blank', '_blank', 'popup,width=560,height=720');
    if (!popup) throw new Error('storage_popup_blocked');
    popup.opener = null;
    const flow = { popup, canceled: false };
    active.current = flow;
    try {
      const { state, url } = await externalStorageAPI.startGoogle(data);
      if (flow.canceled) throw new Error('storage_authentication_failed');
      if (new URL(url).origin !== 'https://accounts.google.com') throw new Error('storage_authentication_failed');
      popup.location.href = url;
      const deadline = Date.now() + 180_000;
      do {
        await new Promise(resolve => setTimeout(resolve, 750));
        if (flow.canceled) throw new Error('storage_authentication_failed');
        if ((await externalStorageAPI.googleStatus(state)).ready) return state;
      } while (Date.now() < deadline);
      throw new Error('storage_authentication_failed');
    } finally {
      if (active.current === flow) active.current = null;
      popup.close();
    }
  };
}
