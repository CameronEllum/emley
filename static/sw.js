/* Minimal service worker: keeps the PWA installable and leaves all requests
   on the network so the gateway never serves stale HTML from a cache. */
self.addEventListener('install', function () {
  self.skipWaiting();
});

self.addEventListener('activate', function (event) {
  event.waitUntil(self.clients.claim());
});

self.addEventListener('fetch', function () {
  // No respondWith(): the browser goes straight to the network.
});
