// PrintBridge service worker: cache the app shell only.
// API calls always go to the local PrintBridge service — never cached,
// never sent anywhere else.
const CACHE = "printbridge-v1";
const SHELL = ["./", "index.html", "app.css", "app.js", "icon.svg", "manifest.webmanifest"];
self.addEventListener("install", e => {
  e.waitUntil(caches.open(CACHE).then(c => c.addAll(SHELL)).then(() => self.skipWaiting()));
});
self.addEventListener("activate", e => {
  e.waitUntil(caches.keys().then(keys =>
    Promise.all(keys.filter(k => k !== CACHE).map(k => caches.delete(k)))));
});
self.addEventListener("fetch", e => {
  const url = new URL(e.request.url);
  if (url.pathname.startsWith("/api/")) return; // live local API
  e.respondWith(
    caches.match(e.request).then(hit => hit || fetch(e.request))
  );
});
