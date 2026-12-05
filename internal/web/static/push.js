// « Notifications sur ce téléphone » (ADR 0013): subscribes this browser to the group's push
// messages. The service worker is registered on the tap that enables them, never on load.
"use strict";

const box = document.getElementById("push");
const logout = document.querySelector("form.me");
const base = logout && logout.getAttribute("action").replace(/\/logout$/, "");
const supported = "serviceWorker" in navigator && "PushManager" in window;
// Set by « Ce n'est pas moi » on a phone getting this group's notifications: the next member picked gets them.
const resume = "pushResume:" + base;

const messages = {
  denied: "Notifications bloquées : réactive-les dans les réglages du téléphone (iPhone : Réglages → Notifications → Concerts).",
  ios: "Sur iPhone : depuis cette page, ⋯ → Partager → Sur l'écran d'accueil, puis ouvre l'appli et retouche ton nom.",
  failed: "Impossible d'activer les notifications ici.",
};

// show reveals the control in one state: off (« Activer »), on (kinds, « Désactiver »), or a message only.
function show(state, message = messages[state] || "") {
  box.querySelector("[data-push-on]").hidden = state !== "off";
  box.querySelector("[data-push-off]").hidden = state !== "on";
  box.querySelector("[data-push-test]").hidden = state !== "on";
  box.querySelector("[data-push-kinds]").hidden = state !== "on";
  box.querySelector("[role=status]").textContent = message;
  box.hidden = false;
}

async function current() {
  const reg = await navigator.serviceWorker.getRegistration("/");
  return reg && reg.pushManager.getSubscription();
}

// post sends the subscription; a member no longer recognised gets redirected to the picker (200).
function post(path, sub, extra = {}) {
  return fetch(base + path, { method: "POST", body: new URLSearchParams({ endpoint: sub.endpoint, ...sub.toJSON().keys, ...extra }) });
}

// forget deletes this group's row, and the browser's subscription once no other group uses it.
// suspend keeps the browser's subscription where the row existed, for the next member to resume.
async function forget(sub, suspend = false) {
  const res = await post("/push/delete", sub);
  if (!res.ok || res.redirected) return;
  const { deleted, elsewhere } = await res.json();
  if (suspend && deleted) localStorage.setItem(resume, "1");
  else if (!elsewhere) await sub.unsubscribe();
}

// resuming reads and clears the mark « Ce n'est pas moi » left; no storage: no resume.
function resuming() {
  try {
    const r = localStorage.getItem(resume) === "1";
    localStorage.removeItem(resume);
    return r;
  } catch {
    return false;
  }
}

function serverKey() {
  const s = atob(box.dataset.key.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(s, (c) => c.charCodeAt(0));
}

function enable() {
  const registering = navigator.serviceWorker.register("/sw.js");
  // Nothing awaited before: Safari asks only within the tap.
  Notification.requestPermission()
    .then(async (permission) => {
      if (permission !== "granted") return show(permission === "denied" ? "denied" : "off");
      await registering;
      const reg = await navigator.serviceWorker.ready;
      const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: serverKey() });
      const res = await post("/push", sub);
      if (res.status !== 204) return show("off", res.redirected ? messages.failed : await res.text());
      show("on", "Notifications activées.");
      // Shows at once what they look like, and that this phone displays them.
      const group = document.querySelector(".brand");
      await reg
        .showNotification(group ? group.textContent.trim() : "Concerts", {
          body: "Notifications activées sur ce téléphone.",
          lang: "fr",
          icon: box.dataset.icon,
        })
        .catch(() => {});
    })
    .catch(() => show("off", messages.failed));
}

// test asks the server for a real push to this phone: the notification itself is the proof.
async function test(button) {
  const sub = await current();
  if (!sub) return show("off");
  button.disabled = true;
  try {
    const res = await post("/push/test", sub);
    if (res.status === 204) show("on", "Essai envoyé : la notification arrive d'ici quelques secondes. Sinon, vérifie les réglages de notifications du téléphone.");
    else show(res.status === 410 ? "off" : "on", res.redirected ? messages.failed : await res.text());
  } finally {
    button.disabled = false;
  }
}

async function disable() {
  const sub = await current();
  if (sub) await forget(sub);
  show("off", "Notifications désactivées.");
}

// The bell's dot: news newer than this phone last saw on « Quoi de neuf ». Both times are the
// server's (RFC 3339 UTC, comparable as strings): a phone's clock running fast would hide news.
const bell = document.querySelector(".bell[data-group]");

function checkBell() {
  const key = "seen:" + bell.dataset.group + ":" + bell.dataset.member;
  const latest = bell.dataset.latest;
  let seen;
  try {
    seen = localStorage.getItem(key) || "";
    if (bell.getAttribute("aria-current") === "page" && latest > seen) localStorage.setItem(key, latest);
  } catch {
    return; // no storage: no dot
  }
  const unseen = bell.getAttribute("aria-current") !== "page" && latest > seen;
  bell.querySelector(".dot").hidden = !unseen;
  bell.setAttribute("aria-label", unseen ? "Quoi de neuf, du nouveau" : "Quoi de neuf");
}

if (bell) {
  checkBell();
  // Back from « Quoi de neuf », the cached main screen must drop its dot.
  window.addEventListener("pageshow", (event) => event.persisted && checkBell());
}

// first shows the settings above the news while this phone gets no notifications: they are what to do here.
function first(state) {
  show(state);
  document.querySelector("main h1").after(box);
}

if (box && navigator.standalone === false) {
  first("ios"); // iPhone Safari: push only works in the home-screen app
} else if (supported) {
  // Re-posted on each member page, settings shown or not: moves this group's row to whoever is now
  // picked on this phone. Only refreshed: a subscription made for another group, or turned off here, stays off here;
  // unless « Ce n'est pas moi » suspended it here: then it is created again for this member.
  current()
    .then(async (sub) => {
      const on = sub && (await post("/push", sub, resuming() ? {} : { refresh: "1" })).status === 204;
      if (!box) return;
      if (on) return show("on");
      first(Notification.permission === "denied" ? "denied" : "off");
    })
    .catch(() => box && first("off"));
}

document.addEventListener("click", (event) => {
  if (event.target.closest("[data-push-on]")) enable();
  else if (event.target.closest("[data-push-test]")) test(event.target.closest("[data-push-test]")).catch(() => show("on", messages.failed));
  else if (event.target.closest("[data-push-off]")) disable().catch(() => show("off", messages.failed));
});

// The kinds save on change (htmx, 204): say so, since nothing else on the page changes.
if (box) {
  box.addEventListener("htmx:afterRequest", (event) => {
    if (!event.target.matches("[data-push-kinds]")) return;
    box.querySelector("[role=status]").textContent = event.detail.successful ? "Enregistré." : "Non enregistré : réessaie.";
  });
}

// « Ce n'est pas moi »: the previous member's notifications stop here; the next member picked gets them.
if (supported && logout) {
  logout.addEventListener("submit", (event) => {
    event.preventDefault();
    current()
      .then((sub) => sub && forget(sub, true))
      .catch(() => {})
      .finally(() => logout.submit());
  });
}
