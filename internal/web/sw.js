// Shows the server's push messages and opens their page; no caching, no offline mode.
"use strict";

const fallback = { title: "Sorties", body: "Du nouveau dans ton groupe.", url: "" };

// A path of this site that a notification may open: a concert, a group, a group by id, or the operator's status page.
function safeURL(url) {
  try {
    const u = new URL(url, self.location.origin);
    if (u.origin === self.location.origin && /^(\/[cgn]\/|\/status$)/.test(u.pathname)) return u.href;
  } catch {
    // not a URL
  }
  return "";
}

self.addEventListener("push", (event) => {
  let m = fallback;
  try {
    m = { ...fallback, ...event.data.json() };
  } catch {
    // unreadable: still show one, iOS revokes push after a silent message
  }
  event.waitUntil(
    self.registration.showNotification(String(m.title), {
      body: String(m.body),
      lang: "fr",
      icon: "@ICON@",
      badge: "@BADGE@",
      data: { url: safeURL(m.url) },
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const url = event.notification.data && event.notification.data.url;
  event.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      const open = windows.find((w) => w.url === url);
      if (open) return open.focus();
      if (url) return self.clients.openWindow(url);
      if (windows[0]) return windows[0].focus();
    })(),
  );
});
