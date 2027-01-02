// The service worker keeps the app shell for a fast reopen and shows ask
// notifications. It never caches an API call: those carry live state.
const CACHE = "f10-shell-v2";
const SHELL = ["/", "/manifest.webmanifest", "/icon.svg", "/icon-192.png"];

self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)));
  self.skipWaiting();
});

self.addEventListener("activate", (e) => {
  e.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

function isAPI(url) {
  return url.pathname.startsWith("/f10.v1.") || url.pathname.startsWith("/agents.v1.");
}

self.addEventListener("fetch", (e) => {
  const url = new URL(e.request.url);
  if (e.request.method !== "GET" || url.origin !== location.origin || isAPI(url)) return;

  // pages: the network first, so a new release shows; the cached shell offline
  if (e.request.mode === "navigate") {
    e.respondWith(fetch(e.request).catch(() => caches.match("/")));
    return;
  }

  // hashed assets never change, so the cache answers once it has them
  if (url.pathname.startsWith("/assets/")) {
    e.respondWith(
      caches.match(e.request).then(
        (hit) =>
          hit ||
          fetch(e.request).then((res) => {
            const copy = res.clone();
            if (res.ok) caches.open(CACHE).then((c) => c.put(e.request, copy));
            return res;
          }),
      ),
    );
  }
});

// placeOf is the project an address names and the page under it. Every tab
// keeps its address on the project's present name, and so does the notification.
function placeOf(url) {
  const [project = "", page = ""] = new URL(url, self.location.origin).pathname.split("/").filter(Boolean);
  return { project, page };
}

// A window on the ask's project comes forward, and no other is taken over. It
// is never reloaded: an answer half written there would be lost.
self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const target = (e.notification.data && e.notification.data.url) || "/";
  const { project } = placeOf(target);
  e.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((wins) => {
      const on = wins.filter((w) => "focus" in w && project && placeOf(w.url).project === project);
      // inbox is what an address from before an update says
      const open = on.find((w) => ["notifications", "inbox"].includes(placeOf(w.url).page));
      if (open) return open.focus();
      if (on.length === 0) return self.clients.openWindow(target);
      on[0].postMessage({ open: target });
      return on[0].focus();
    }),
  );
});
