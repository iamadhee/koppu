// Koppu keeps its own pages on the device, so that it opens immediately.
// It never keeps your files: /api and /raw always go to the server.
const CACHE = 'koppu-1';
addEventListener('install', () => skipWaiting());
addEventListener('activate', (e) => e.waitUntil(caches.keys().then((k) => Promise.all(k.filter((n) => n !== CACHE).map((n) => caches.delete(n)))).then(() => clients.claim())));
addEventListener('fetch', (e) => {
  const u = new URL(e.request.url);
  if (e.request.method !== 'GET' || u.origin !== location.origin || /^\/(api|raw|healthz)(\/|$)/.test(u.pathname)) return;
  if (u.pathname.startsWith('/assets/')) e.respondWith(asset(e.request));
  else if (e.request.mode === 'navigate') e.respondWith(page(e));
});
async function asset(r) {
  const c = await caches.open(CACHE), hit = await c.match(r);
  if (hit) return hit;
  const a = await fetch(r);
  if (a.ok) void c.put(r, a.clone());
  return a;
}
// Show the page from the device, and get the new version for the next time.
async function page(e) {
  const c = await caches.open(CACHE), hit = await c.match('/');
  const net = fetch('/', { cache: 'no-cache' }).then(async (a) => {
    if (!a.ok) return a;
    const t = await a.clone().text(), old = hit && (await hit.clone().text());
    if (t !== old) {
      await c.put('/', a.clone());
      const keep = new Set([...t.matchAll(/\/assets\/[^"]+/g)].map((m) => m[0]));
      if (old) for (const k of await c.keys()) { const p = new URL(k.url).pathname; if (p.startsWith('/assets/') && !keep.has(p) && old.includes(p)) await c.delete(k); }
    }
    return a;
  });
  if (!hit) return net;
  e.waitUntil(net.catch(() => {}));
  return hit;
}
