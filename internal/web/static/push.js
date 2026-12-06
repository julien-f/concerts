// « Notifications sur cet appareil » (ADR 0013): subscribes this browser to the group's push
// messages. The service worker is registered on the tap that enables them, never on load.
"use strict";

const box = document.getElementById("push");
const logout = document.querySelector("form.me");
const base = logout && logout.getAttribute("action").replace(/\/logout$/, "");
const supported = "serviceWorker" in navigator && "PushManager" in window;
// Set by « Ce n'est pas moi » on a phone getting this group's notifications: the next member picked gets them.
const resume = "pushResume:" + base;

const messages = {
  denied: "Notifications bloquées : réactive-les dans les réglages de l'appareil ou du navigateur (iPhone : Réglages → Notifications → cette appli).",
  // The menu differs between iOS versions (share button in the toolbar, or under « ⋯ »): both are named.
  ios: "Sur iPhone, les notifications passent par l'appli de l'écran d'accueil : touche le bouton Partager (ou « ⋯ » puis Partager), puis « Sur l'écran d'accueil ». Ouvre ensuite l'appli depuis sa nouvelle icône et touche ton nom.",
  failed: "Impossible d'activer les notifications ici.",
};

// show reveals the control in one state: off (what they bring, « Activer les notifications »), on (kinds,
// « Désactiver »), or a message only.
function show(state, message = messages[state] || "") {
  setPushOff(state !== "on");
  box.querySelector("[data-push-what]").hidden = state !== "off";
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
        .showNotification(group ? group.textContent.trim() : "Sorties", {
          body: "Notifications activées sur cet appareil.",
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
    if (res.status === 204) show("on", "Essai envoyé : la notification arrive d'ici quelques secondes. Sinon, vérifie les réglages de notifications de l'appareil.");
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

const bell = document.querySelector(".bell");
let unseen = false;
let pushOff = false;

function labelBell() {
  bell.setAttribute("aria-label", "Quoi de neuf" + (pushOff ? ", notifications désactivées" : "") + (unseen ? ", du nouveau" : ""));
}

// The bell is crossed out while this phone gets none of this group's notifications.
function setPushOff(off) {
  if (!bell) return;
  pushOff = off;
  bell.classList.toggle("off", off);
  bell.querySelector("use").setAttribute("href", off ? "#i-bell-off" : "#i-bell");
  labelBell();
}

// The bell's dot: news newer than this phone last saw on « Quoi de neuf ». Both times are the
// server's (RFC 3339 UTC, comparable as strings): a phone's clock running fast would hide news.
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
  unseen = bell.getAttribute("aria-current") !== "page" && latest > seen;
  bell.querySelector(".dot").hidden = !unseen;
  labelBell();
}

if (bell && bell.dataset.group) {
  checkBell();
  // Back from « Quoi de neuf », the cached main screen must drop its dot.
  window.addEventListener("pageshow", (event) => event.persisted && checkBell());
}

// status shows whether this phone gets this group's notifications: the bell on every page, the
// settings on « Quoi de neuf », first while off since they are what to do there.
function status(state) {
  if (!box) return setPushOff(state !== "on");
  show(state);
  if (state !== "on") document.querySelector("main h1").after(box);
}

if (navigator.standalone === false) {
  status("ios"); // iPhone Safari: push only works in the home-screen app
} else if (supported) {
  // Re-posted on each member page, settings shown or not: moves this group's row to whoever is now
  // picked on this phone. Only refreshed: a subscription made for another group, or turned off here, stays off here;
  // unless « Ce n'est pas moi » suspended it here: then it is created again for this member.
  current()
    .then(async (sub) => {
      const on = sub && (await post("/push", sub, resuming() ? {} : { refresh: "1" })).status === 204;
      status(on ? "on" : Notification.permission === "denied" ? "denied" : "off");
    })
    .catch(() => status("off"));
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
