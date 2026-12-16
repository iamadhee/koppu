// Koppu keeps its own pages on the device, so that it opens immediately.
// It never keeps your files: /api and /raw always go to the server.
const CACHE = 'koppu-2';
addEventListener('install', () => skipWaiting());
addEventListener('activate', (e) => e.waitUntil(caches.keys().then((k) => Promise.all(k.filter((n) => n !== CACHE).map((n) => caches.delete(n)))).then(() => clients.claim())));
addEventListener('fetch', (e) => {
  const u = new URL(e.request.url);
  if (e.request.method !== 'GET' || u.origin !== location.origin || /^\/(api|raw|dav|healthz|licenses\.txt)(\/|$)/.test(u.pathname)) return;
  if (u.pathname.startsWith('/assets/')) e.respondWith(asset(e.request));
  else if (e.request.mode === 'navigate') e.respondWith(page(e));
});
async function asset(r) {
  const c = await caches.open(CACHE), hit = await c.match(r);
  if (hit) return hit;
  const a = await fetch(r);
  if (a.ok) {
    await c.put(r, a.clone());
    // The names change with each version, so remove the oldest files.
    const all = (await c.keys()).filter((k) => new URL(k.url).pathname !== '/');
    for (const k of all.slice(0, Math.max(0, all.length - 80))) await c.delete(k);
  }
  return a;
}
// The server gives the newest version. If it does not answer in a short time, use the copy on the device.
async function page(e) {
  const c = await caches.open(CACHE);
  const net = fetch('/', { cache: 'no-cache' }).then(async (a) => { if (a.ok) await c.put('/', a.clone()); return a; });
  e.waitUntil(net.catch(() => {}));
  const hit = await c.match('/');
  if (!hit) return net;
  const a = await Promise.race([net.catch(() => hit), new Promise((ok) => setTimeout(ok, 800, hit))]);
  return a.ok ? a : hit;
}
