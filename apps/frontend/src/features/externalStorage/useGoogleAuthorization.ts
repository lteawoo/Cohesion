import { useEffect, useRef, useState } from 'react';
import { externalStorageAPI } from './api';

type AuthorizationFlow = {
  popup: Window;
  start: ReturnType<typeof externalStorageAPI.startGoogle>;
  polling: AbortController;
  cancellation?: Promise<string>;
};

function cancelFlow(flow: AuthorizationFlow) {
  if (flow.cancellation) return;
  flow.cancellation = flow.start.then(async ({ state }) => {
    try {
      await externalStorageAPI.cancelGoogle(state);
      return 'storage_oauth_canceled';
    } catch (error) {
      if (error instanceof Error && error.message === 'storage_oauth_completed') return error.message;
      return 'storage_oauth_cancel_unconfirmed';
    }
  }, () => 'storage_oauth_canceled');
  flow.polling.abort();
  flow.popup.close();
}

export function useGoogleAuthorization() {
  const active = useRef<AuthorizationFlow | null>(null);
  const [authorizing, setAuthorizing] = useState(false);

  useEffect(() => () => {
    const flow = active.current;
    active.current = null;
    if (flow) cancelFlow(flow);
  }, []);

  function cancel() {
    if (active.current) cancelFlow(active.current);
  }

  async function authorize(data: { name?: string; connectionId?: number }): Promise<string> {
    const popup = window.open('about:blank', '_blank', 'popup,width=560,height=720');
    if (!popup) throw new Error('storage_popup_blocked');
    popup.opener = null;
    const flow: AuthorizationFlow = {
      popup,
      start: externalStorageAPI.startGoogle(data),
      polling: new AbortController(),
    };
    const { signal } = flow.polling;
    active.current = flow;
    setAuthorizing(true);
    try {
      const { state, url } = await flow.start;
      signal.throwIfAborted();
      if (new URL(url).origin !== 'https://accounts.google.com') throw new Error('storage_authentication_failed');
      popup.location.href = url;
      const deadline = Date.now() + 180_000;
      do {
        await new Promise(resolve => setTimeout(resolve, 750));
        signal.throwIfAborted();
        const result = await externalStorageAPI.googleStatus(state, signal);
        signal.throwIfAborted();
        if (result.ready) return state;
      } while (Date.now() < deadline);
      throw new Error('storage_authentication_failed');
    } catch (error) {
      if (flow.cancellation) throw new Error(await flow.cancellation);
      throw error;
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
