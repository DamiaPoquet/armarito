const CACHE = 'armarito-shell-v4';
const LISTS = 'armarito-shopping';
const SHELL = [
  '/static/css/app.css?v=4',
  '/static/js/app.js?v=4',
  '/static/js/scan.js?v=4',
  '/static/js/barcode1d.js?v=4',
  '/static/js/fallbacks.js',
  '/static/js/forms.js',
  '/static/js/pantry.js?v=4',
  '/static/art/mark.svg',
  '/static/art/app-icon.png',
  '/static/art/pantry.webp',
  '/static/art/kitchen.webp',
  '/static/fonts/dm-sans.woff2',
  '/static/fonts/fraunces.woff2',
  '/static/js/components.js?v=4',
  '/static/js/offline-shop.js?v=4',
  '/static/manifest.webmanifest?v=4',
];

self.addEventListener('install', event => {
  event.waitUntil(caches.open(CACHE).then(cache => cache.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', event => {
  event.waitUntil(caches.keys()
    .then(keys => Promise.all(keys.filter(k => k.startsWith('armarito-shell-') && k !== CACHE).map(k => caches.delete(k))))
    .then(() => self.clients.claim()));
});

// Only a shopping list explicitly opened in store mode needs an offline copy.
async function shoppingPage(request) {
  const cache = await caches.open(LISTS);
  try {
    const response = await fetch(request);
    if (response.ok && !response.redirected) await cache.put(request, response.clone()).catch(() => {});
    else await cache.delete(request);
    return response;
  } catch (error) {
    const saved = await cache.match(request);
    if (saved) return saved;
    throw error;
  }
}

self.addEventListener('fetch', event => {
  const url = new URL(event.request.url);
  if (url.origin !== self.location.origin || event.request.method !== 'GET') return;
  if (SHELL.includes(url.pathname + url.search)) {
    event.respondWith(caches.open(CACHE).then(cache => cache.match(event.request)).then(hit => hit || fetch(event.request)));
  } else if (url.pathname.startsWith('/shopping') && url.searchParams.get('mode') === 'shop') {
    event.respondWith(shoppingPage(event.request));
  }
});
