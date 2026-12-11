import { useEffect, useRef, useState } from 'react';
import { externalStorageAPI } from './api';

export function useGoogleAuthorization() {
  const active = useRef<{ canceled: boolean; popup: Window } | null>(null);
  const [authorizing, setAuthorizing] = useState(false);

  useEffect(() => () => {
    if (active.current) {
      active.current.canceled = true;
      active.current.popup.close();
      active.current = null;
    }
  }, []);

  function cancel() {
    const flow = active.current;
    if (flow) {
      flow.canceled = true;
      flow.popup.close();
      active.current = null;
    }
    setAuthorizing(false);
  }

  async function authorize(data: { name?: string; connectionId?: number }): Promise<string> {
    const popup = window.open('about:blank', '_blank', 'popup,width=560,height=720');
    if (!popup) throw new Error('storage_popup_blocked');
    popup.opener = null;
    const flow = { popup, canceled: false };
    active.current = flow;
    setAuthorizing(true);
    try {
      const { state, url } = await externalStorageAPI.startGoogle(data);
      if (flow.canceled) throw new Error('storage_oauth_canceled');
      if (new URL(url).origin !== 'https://accounts.google.com') throw new Error('storage_authentication_failed');
      popup.location.href = url;
      const deadline = Date.now() + 180_000;
      do {
        await new Promise(resolve => setTimeout(resolve, 750));
        if (flow.canceled) throw new Error('storage_oauth_canceled');
        const result = await externalStorageAPI.googleStatus(state);
        if (flow.canceled) throw new Error('storage_oauth_canceled');
        if (result.ready) return state;
      } while (Date.now() < deadline);
      throw new Error('storage_authentication_failed');
    } finally {
      if (active.current === flow) {
        active.current = null;
        setAuthorizing(false);
      }
      popup.close();
    }
  }

  return { authorize, authorizing, cancel };
}
