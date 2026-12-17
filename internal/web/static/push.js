// The member pages' script: answers tapped while one is sending (at the end), and « Notifications sur cet
// appareil » (ADR 0013): subscribes this browser to the group's push messages, from « Quoi de neuf » or the
// offer after « J'y vais ». The service worker is registered on the tap that enables them, never on load.
"use strict";

const script = document.currentScript; // carries the group's base path, the VAPID key and the first notification's icon
const box = document.getElementById("push");
const base = script.dataset.base;
const supported = "serviceWorker" in navigator && "PushManager" in window;

const oneApp = "Une seule appli sur l'écran d'accueil suffit pour tous tes groupes.";
const messages = {
  denied: "Notifications bloquées : réactive-les dans les réglages de l'appareil ou du navigateur (iPhone : Réglages → Notifications → cette appli).",
  // The menu differs between iOS versions (share button in the toolbar, or under « ⋯ »): both are named.
  ios: "Sur iPhone, les notifications passent par l'appli de l'écran d'accueil : touche le bouton Partager (ou « ⋯ » puis Partager), puis « Sur l'écran d'accueil ». Ouvre ensuite l'appli depuis sa nouvelle icône et touche ton nom.\n" + oneApp,
  failed: "Impossible d'activer les notifications ici.",
};

let pushState; // this phone's for this group, once known: on, off, denied or ios
let quiet = "quiet" in script.dataset; // this group's kinds send nothing

// show reveals the control in one state: off (what they bring, « Activer les notifications »), on (kinds,
// « Désactiver »), or a message only.
function show(state, message = messages[state] || "") {
  pushState = state;
  setPushOff(state !== "on");
  box.querySelector("[data-push-what]").hidden = state !== "off";
  box.querySelector("[data-push-on]").hidden = state !== "off";
  box.querySelector("[data-push-off]").hidden = state !== "on";
  box.querySelector("[data-push-test]").hidden = state !== "on";
  box.querySelector("[data-push-kinds]").hidden = state !== "on";
  box.querySelector("[role=status]").innerText = message;
  box.hidden = false;
}

async function current() {
  const reg = await navigator.serviceWorker.getRegistration("/");
  return reg && reg.pushManager.getSubscription();
}

// post sends the subscription; a member no longer recognised gets redirected to the invitation (200).
function post(path, sub, extra = {}) {
  return fetch(base + path, { method: "POST", body: new URLSearchParams({ endpoint: sub.endpoint, ...sub.toJSON().keys, ...extra }) });
}

// forget turns this browser off in every group, then drops its subscription; resolves to the server's outcome.
async function forget(sub) {
  const res = await post("/push/delete", sub);
  if (!res.ok || res.redirected) return "";
  await sub.unsubscribe();
  return (await res.json()).message;
}

function serverKey() {
  const s = atob(script.dataset.key.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(s, (c) => c.charCodeAt(0));
}

// subscribe resolves to the state to show and its message.
function subscribe() {
  const registering = navigator.serviceWorker.register("/sw.js");
  // Nothing awaited before: Safari asks only within the tap.
  return Notification.requestPermission()
    .then(async (permission) => {
      if (permission !== "granted") return { state: permission === "denied" ? "denied" : "off" };
      await registering;
      const reg = await navigator.serviceWorker.ready;
      const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: serverKey() });
      const res = await post("/push", sub);
      if (!res.ok || res.redirected) return { state: "off", message: res.redirected ? messages.failed : await res.text() };
      // The groups subscribed, then those without a link here.
      let { message } = await res.json();
      if (navigator.standalone) message += "\n" + oneApp;
      // Shows at once what they look like, and that this phone displays them.
      const group = document.querySelector(".brand");
      reg
        .showNotification(group ? group.textContent.trim() : "Sorties", {
          body: "Notifications activées sur cet appareil.",
          lang: "fr",
          icon: script.dataset.icon,
        })
        .catch(() => {});
      return { state: "on", message };
    })
    .catch(() => ({ state: "off", message: messages.failed }));
}

function enable() {
  subscribe().then(({ state, message }) => show(state, message));
}

// The offer after « J'y vais »: shown while this phone gets none of this group's notifications, on
// at most 3 visits (no storage, no cap: no offer). Its parts: the offer, then what came once on.
let offerAllowed;

function revealOffers() {
  const offers = document.querySelectorAll("[data-push-offer][hidden]");
  if (pushState !== "off" || !offers.length) return;
  try {
    if (offerAllowed === undefined) {
      const n = +localStorage.getItem("pushOffers");
      if ((offerAllowed = n < 3)) localStorage.setItem("pushOffers", n + 1);
    }
  } catch {
    offerAllowed = false;
  }
  if (!offerAllowed) return;
  for (const o of offers) o.hidden = false;
  // Added to « <Quoi> : J'y vais. », which htmx wrote out of band.
  const said = document.getElementById("answer-status");
  if (said) said.textContent += " " + offers[0].dataset.said;
}

function offer(tapped) {
  subscribe().then(({ state, message }) => {
    pushState = state;
    setPushOff(state !== "on");
    if (state === "on") {
      for (const o of document.querySelectorAll("[data-push-offer]")) {
        o.firstChild.hidden = true;
        o.lastChild.hidden = false;
      }
      message = tapped.lastChild.firstChild.textContent;
    } else if (state === "off" && !message) return; // the prompt dismissed
    else tapped.textContent = message ||= messages[state];
    const said = document.getElementById("answer-status");
    if (said) said.textContent = message;
    tapped.focus();
  });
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
  show("off", (sub && (await forget(sub))) || "Notifications désactivées.");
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
  pushOff = off || quiet;
  bell.classList.toggle("off", pushOff);
  bell.querySelector("use").setAttribute("href", pushOff ? "#i-bell-off" : "#i-bell");
  labelBell();
}

// The bell's dot: news newer than the member last saw on « Quoi de neuf », on any device (data-seen,
// the server's) or on this phone (storage: a cached page's data-seen is stale on the back button). All
// times are the server's (RFC 3339 UTC, comparable as strings): a phone's clock running fast would hide news.
function checkBell() {
  const key = "seen:" + bell.dataset.group + ":" + bell.dataset.member;
  const latest = bell.dataset.latest;
  let seen;
  try {
    seen = localStorage.getItem(key) || "";
    // « Quoi de neuf » stores what it shows as seen, up to the last elapsed second (data-up-to).
    const upTo = bell.dataset.upTo;
    if (bell.getAttribute("aria-current") === "page" && upTo > seen) localStorage.setItem(key, upTo);
  } catch {
    return; // no storage: no dot
  }
  if ((bell.dataset.seen || "") > seen) seen = bell.dataset.seen;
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
  pushState = state;
  revealOffers();
  if (!box) return setPushOff(state !== "on");
  show(state);
  if (state !== "on") document.querySelector("main h1").after(box);
}

if (navigator.standalone === false) {
  status("ios"); // iPhone Safari: push only works in the home-screen app
} else if (supported) {
  // Re-posted on each member page, settings shown or not: adds this group only where this device already subscribed,
  // so a group joined later follows, and a browser turned off stays off.
  current()
    .then(async (sub) => {
      const on = sub && (await post("/push", sub, { refresh: "1" })).status === 204;
      status(on ? "on" : Notification.permission === "denied" ? "denied" : "off");
    })
    .catch(() => status("off"));
}

document.addEventListener("click", (event) => {
  if (event.target.closest("[data-push-on]")) enable();
  else if (event.target.closest("[data-push-offer-on]")) offer(event.target.closest("[data-push-offer]"));
  else if (event.target.closest("[data-push-test]")) test(event.target.closest("[data-push-test]")).catch(() => show("on", messages.failed));
  else if (event.target.closest("[data-push-off]")) disable().catch(() => show("off", messages.failed));
});

document.addEventListener("htmx:load", revealOffers);

// The kinds save on change (htmx, 204): say so, since nothing else on the page changes.
if (box) {
  const form = box.querySelector("[data-push-kinds]");
  // A scope shows its kinds alone, disabling the others' before htmx reads the form (capture); « Rien » hides
  // the « À faire » sentence, which it stops too.
  form.addEventListener(
    "change",
    (e) => {
      if (e.target.name !== "scope") return;
      form.querySelectorAll(".push-scoped").forEach((f) => (f.disabled = f.hidden = !f.previousElementSibling.firstChild.checked));
      form.querySelector("#push-todo").hidden = e.target.value === "none";
    },
    true,
  );
  box.addEventListener("htmx:afterRequest", (event) => {
    if (event.target !== form) return;
    box.querySelector("[role=status]").textContent = event.detail.successful ? "Enregistré." : "Non enregistré : réessaie.";
    if (event.detail.successful) quiet = new FormData(form).get("scope") === "none"; // « À faire » is sent but there
    setPushOff(pushState !== "on");
  });
}

// « Me déconnecter »: the server deletes this device's rows of every group; the browser drops its subscription too,
// so whoever signs in here next starts with notifications off.
const signOut = document.querySelector("form[data-sign-out]");
if (supported && signOut) {
  signOut.addEventListener("submit", (event) => {
    event.preventDefault();
    current()
      .then((sub) => sub && sub.unsubscribe())
      .catch(() => {})
      .finally(() => signOut.submit());
  });
}

// A tap on an answer while its card's last one is sending waits, then goes with the values it was
// tapped with: aborting the first could not recall it from the server, where it could land last.
let held;

document.addEventListener("htmx:confirm", (event) => {
  const form = event.detail.elt;
  if (!form.closest(".statuses")?.querySelector(".htmx-request")) return;
  event.preventDefault();
  held = { id: form.querySelector("button").id, values: htmx.values(form) };
});

function release() {
  const b = held && document.getElementById(held.id);
  if (!b || b.closest(".statuses").querySelector(".htmx-request")) return;
  const { values } = held;
  held = null;
  htmx.ajax("POST", b.form.getAttribute("data-hx-post"), { source: b.form, target: b.closest(".statuses"), swap: "outerHTML", values });
}

document.addEventListener("htmx:afterSettle", release);
// A failed request swaps nothing: released once htmx has cleared it.
document.addEventListener("htmx:afterRequest", (event) => event.detail.failed && setTimeout(release));
