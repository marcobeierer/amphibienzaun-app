const CACHE = "amphibienzaun-v2";
const ASSETS = [
  "/",
  "/login",
  "/admin/login",
  "/static/app.css",
  "/static/app.js",
  "/manifest.webmanifest"
];

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(ASSETS)));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) => Promise.all(keys.filter((key) => key !== CACHE).map((key) => caches.delete(key))))
  );
});

self.addEventListener("fetch", (event) => {
  if (event.request.method !== "GET") return;

  let requestURL;
  try {
    requestURL = new URL(event.request.url);
  } catch {
    return;
  }

  const isHTTP = requestURL.protocol === "http:" || requestURL.protocol === "https:";
  if (!isHTTP) return;

  event.respondWith(
    fetch(event.request)
      .then((response) => {
        const responseURL = response.url ? new URL(response.url) : requestURL;
        const canCacheResponse = responseURL.protocol === "http:" || responseURL.protocol === "https:";

        if (canCacheResponse && response.status === 200) {
          const clone = response.clone();
          caches
            .open(CACHE)
            .then((cache) => cache.put(requestURL.href, clone))
            .catch(() => {});
        }

        return response;
      })
      .catch(() => caches.match(event.request).then((response) => response || caches.match("/login")))
  );
});
