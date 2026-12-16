// Connects a film to the video element.
import type Hls from 'hls.js';
import type { Can } from './film';

/** Safari plays a list of parts itself. On an iPhone, this is the only good way. */
const apple = navigator.vendor.startsWith('Apple') && document.createElement('video').canPlayType('application/vnd.apple.mpegurl') !== '';

export function can(v: HTMLVideoElement): Can {
  const file = (t: string) => v.canPlayType(t) !== '';
  const M = (globalThis as { MediaSource?: typeof MediaSource }).MediaSource;
  return { file, part: (t) => (!apple && M ? M.isTypeSupported(t) : apple && file(t)), apple };
}

/** Why a film does not play. With "way", a different way can help. */
export type Trouble = 'way' | 'busy' | 'offline';

/** Plays the list of parts from a time. The result ends the connection. */
export function parts(v: HTMLVideoElement, url: string, at: number, trouble: (t: Trouble) => void): () => void {
  if (apple) {
    v.src = url;
    return () => {};
  }
  let h: Hls | undefined, over = false, again = 0;
  import('hls.js/light').then(({ default: Hls }) => {
    if (over) return;
    // The server can need some seconds for the first part of a conversion.
    const load = { default: { maxTimeToFirstByteMs: 40_000, maxLoadTimeMs: 120_000, timeoutRetry: { maxNumRetry: 1, retryDelayMs: 0, maxRetryDelayMs: 0 }, errorRetry: { maxNumRetry: 2, retryDelayMs: 500, maxRetryDelayMs: 3000 } } };
    h = new Hls({ startPosition: at, enableWorker: false, maxBufferLength: 30, maxMaxBufferLength: 60, backBufferLength: 30, maxBufferSize: 150e6, fragLoadPolicy: load, playlistLoadPolicy: load, manifestLoadPolicy: load });
    h.on(Hls.Events.ERROR, (_, e) => {
      if (!e.fatal || over) return;
      const code = e.response?.code ?? 0;
      if (e.type === Hls.ErrorTypes.MEDIA_ERROR && again++ < 2) h!.recoverMediaError();
      else trouble(e.type === Hls.ErrorTypes.NETWORK_ERROR && !code ? 'offline' : code === 503 ? 'busy' : 'way');
    });
    h.loadSource(url);
    h.attachMedia(v);
  }, () => trouble('offline'));
  return () => { over = true; h?.destroy(); };
}
