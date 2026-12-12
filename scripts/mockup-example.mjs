// Spec for scripts/mockup: the reference board of lot 2 (2026-12-07). Copy it for a new batch.
// Steps run in the page on a copy of the body, as (root, h): h.one(sel), h.byText(sel, start), h.add(el, class),
// h.html(markup) → fragment; each throws when nothing matches. `.is-hover`/`.is-active` freeze hover and press,
// `.htmx-request` a request in flight.

// Paths are relative to the demo group's link; the member is Léa.
export const phones = [
  {
    path: "/concerts/1",
    label: "Page d'une sortie · clair",
    caption: "figés : envoi de « J'y vais », survol du 1er lien Agenda",
    state: (root, h) => {
      h.add(h.one("main .ticket .mine"), "htmx-request");
      h.add(h.one(".facts-list dd.links a.pill"), "is-hover");
    },
  },
  {
    path: "/concerts/1",
    dark: true,
    bottom: true,
    label: "Page d'une sortie · sombre, bas",
    caption: "figés : appui sur « Billetterie », survol de « Modifier »",
    state: (root, h) => {
      h.add(h.byText("a", "Billetterie"), "is-active");
      h.add(h.byText("a", "Modifier"), "is-hover");
    },
  },
  {
    path: "/concerts/1/edit",
    bottom: true,
    label: "Formulaire · clair, bas",
    caption: "figés : envoi de « Relire », survol de « Enregistrer »",
    state: (root, h) => {
      h.add(h.byText("button", "Relire la billetterie"), "htmx-request");
      h.add(h.one(".prefill .wait"), "htmx-request");
      h.add(h.byText("button.button", "Enregistrer"), "is-hover");
    },
  },
  {
    path: "/news",
    dark: true,
    label: "Quoi de neuf · sombre",
    caption: "figés : survol de « J'y vais » (Pomme) et d'un titre",
    state: (root, h) => {
      h.add(h.one("#c45-going"), "is-hover");
      h.add(h.one("main section:nth-of-type(2) .panel h3 a"), "is-hover");
    },
  },
];

// One board per variant: `css` is added after style.css (rules under `.ph`, `.ph.dark` for dark mode);
// `markup` maps a phone's path to a step run before its state.
export const boards = [
  {
    file: "Lot2-actuel.dc.html",
    title: "Lot 2 · Actuel",
    sub: "Référence : main, mêmes états figés que les variantes.",
  },
];
