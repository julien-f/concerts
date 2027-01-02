// Driven by verify-ui.sh: visits each screen at 390 px, runs each screen's own
// check, then at 390 and 768 px (phone, narrowest desktop layout) checks for
// horizontal overflow (also at 390 px with text at 200 %) and runs axe-core in
// light and dark mode, saving a screenshot of each; saves the server HTML for vnu,
// checks the colours axe cannot see (stub fills, member tones, pressed borders)
// and checks the group page weight.
import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { gzipSync } from "node:zlib";

const [tools, groupURL, htmlDir, maxWeight, otherURL, shotsDir, demoDB] = process.argv.slice(2);
const require = createRequire(`${tools}/node_modules/`);
const { chromium } = require("playwright-core");
const axeSource = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

// Each screen gets the page and returns the navigation response to check, or null
// for an in-page change (htmx swap), whose DOM is then checked as is.
// Screens run in order and share cookies, so later ones can rely on earlier steps.
// The group page's two selectors (their nav).
const genre = '[aria-label="Genre"]';
const venue = '[aria-label="Annoncé par"]';
const submit = (p, selector) => Promise.all([p.waitForNavigation(), p.click(selector)]).then(([r]) => r);
// htmx focuses an autofocus element once the swap settles, after the new content is in.
// While an htmx request is held (at 320 px, text at 200 %): `ring`'s ::before spins, the form's buttons dim to 0.85
// and, with `still`, the form and its buttons keep their boxes; with reduced motion the ring stays, still. `release`
// then continues or aborts the request. Returns a problem or null.
const sending = async (p, { click, form, ring, url, still, release }) => {
  let hold;
  const held = new Promise((resolve) => (hold = resolve));
  await p.route(url, (route) => hold(route), { times: 1 });
  await p.setViewportSize({ width: 320, height: 844 });
  await p.evaluate(() => (document.documentElement.style.fontSize = "200%"));
  const boxes = () =>
    p.$eval(form, (f) => {
      const o = f.getBoundingClientRect();
      return [f, ...f.querySelectorAll("button")]
        .map((e) => {
          const b = e.getBoundingClientRect();
          return [b.x - o.x, b.y - o.y, b.width, b.height].map(Math.round).join(",");
        })
        .join(" ");
    });
  const ringStyle = () =>
    p.$eval(ring, (e) => {
      const s = getComputedStyle(e, "::before");
      return s.content === "none" || !parseFloat(s.width) ? null : s.animationName;
    });
  const rest = await boxes();
  await p.click(click);
  const route = await Promise.race([held, new Promise((resolve) => setTimeout(resolve, 5000))]);
  if (!route) {
    await p.unrouteAll();
    await p.evaluate(() => (document.documentElement.style.fontSize = ""));
    await p.setViewportSize({ width: 390, height: 844 });
    return `no request to ${url} within 5 s of clicking ${click}`;
  }
  const spin = await ringStyle();
  const during = await boxes();
  const dim = await p.$eval(form, (f) => getComputedStyle(f.querySelector("button")).opacity);
  await p.emulateMedia({ reducedMotion: "reduce" });
  const reduced = await ringStyle();
  await p.emulateMedia({ reducedMotion: "no-preference" });
  // Forced colors paint transparent borders: the ring's gap is set to Canvas, unlike its other sides.
  await p.emulateMedia({ forcedColors: "active" });
  const gap = await p.$eval(ring, (e) => {
    const s = getComputedStyle(e, "::before");
    return s.borderRightColor !== s.borderTopColor;
  });
  await p.emulateMedia({ forcedColors: "none" });
  await release(route);
  await p.waitForFunction(() => !document.querySelector(".htmx-request"));
  await p.evaluate(() => (document.documentElement.style.fontSize = ""));
  await p.setViewportSize({ width: 390, height: 844 });
  if (!spin || spin === "none") return `no spinning ring while sending (${click})`;
  if (!gap) return `in forced colors the ring has no gap (${click})`;
  if (reduced !== "none") return `with reduced motion the ring is gone or spins (${click}): ${reduced}`;
  if (dim !== "0.85") return `sending dims to ${dim}, want 0.85 (${click})`;
  if (still && during !== rest) return `sending moves the layout (${click}): ${rest} → ${during}`;
  return null;
};
// The « Quoi de neuf » tab's dot, shown by push.js with its hidden « , du nouveau ».
const bellDot = (p) => p.$eval(".bell .dot", (d) => !d.hidden && d.textContent === ", du nouveau" && !d.closest(".bell").hasAttribute("aria-label"));
const focusOn = (p, id) =>
  p.waitForFunction((id) => document.activeElement?.id === id, id, { timeout: 2000 }).then(() => true, () => false);
// Genre families with a stub fill (--fam-<f>-bg; « Autres » has none) and member tones (--tone-<n>), read from the
// served stylesheet so a family or tone added in Go and CSS is checked without editing this script.
const cssNames = (p) =>
  p.evaluate(() => {
    const names = new Set();
    const walk = (rules) => {
      for (const r of rules) {
        for (const n of r.style ?? []) names.add(n);
        if (r.cssRules) walk(r.cssRules);
      }
    };
    for (const s of document.styleSheets) walk(s.cssRules);
    const all = [...names];
    const families = all.flatMap((n) => /^--fam-(.+)-bg$/.exec(n)?.[1] ?? []);
    const tones = all.filter((n) => /^--tone-\d+$/.test(n)).map((n) => n.slice(2));
    if (!families.length || !tones.length) throw new Error("the stylesheet defines no --fam-*-bg or no --tone-*");
    return { families, tones };
  });
// The picker's names: each button named by the first name alone (its disc hidden), the disc left of the name.
const pickerNames = async (p) => {
  const names = await p.$$eval(".names button", (bs) => bs.map((b) => b.textContent.replace(b.querySelector(".disc")?.textContent ?? "", "")));
  if (names.length < 1) return "no name in the invitation";
  for (const name of names) {
    const button = p.getByRole("button", { name, exact: true });
    if ((await button.count()) !== 1) return `no button named exactly « ${name} »`;
    const [disc, text] = await button.evaluate((b) => [b.querySelector(".disc").getBoundingClientRect(), b.getBoundingClientRect()].map((r) => r.left));
    if (disc - text > 20) return `the disc of « ${name} » is not left-aligned`;
  }
  return null;
};
// The four ratings of sel: one row, 2 × 2 or one column (never 3 + 1), each word whole, at 320 and 390 px, text at 100
// and 200 %.
const ratingRows = async (p, sel) => {
  for (const width of [320, 390]) {
    for (const size of ["", "200%"]) {
      await p.setViewportSize({ width, height: 844 });
      const rows = await p.$eval(sel, (g, size) => {
        document.documentElement.style.fontSize = size;
        const bs = [...g.querySelectorAll("button")];
        const tops = bs.map((b) => Math.round(b.getBoundingClientRect().top));
        const cut = bs.some((b) => b.scrollWidth > b.clientWidth);
        document.documentElement.style.fontSize = "";
        const counts = [...new Set(tops)].map((t) => tops.filter((u) => u === t).length);
        return cut ? "a cut word" : counts.join(" + ");
      }, size);
      await p.setViewportSize({ width: 390, height: 844 });
      if (!["4", "2 + 2", "1 + 1 + 1 + 1"].includes(rows)) return `at ${width} px${size && `, text at ${size}`}, the ratings are ${rows}`;
    }
  }
  return null;
};
// Forced colors drop fills and shadows: in the group sel, a pressed segment keeps a solid frame (border plus outline) its
// neighbours lack, and every unpressed segment stays outlined, unlike the Canvas behind it.
const forcedFrames = async (p, sel) => {
  await p.emulateMedia({ forcedColors: "active" });
  const segments = await p.$eval(sel, (g) => {
    const canvas = getComputedStyle(document.body).backgroundColor;
    return [...g.querySelectorAll("button")].map((b) => {
      const s = getComputedStyle(b);
      const drawn = s.borderTopStyle === "solid" && s.borderTopWidth !== "0px" && ![canvas, "rgba(0, 0, 0, 0)"].includes(s.borderTopColor);
      return { pressed: b.getAttribute("aria-pressed") === "true", frame: `${s.borderTopColor}/${s.outlineStyle}`, drawn };
    });
  });
  await p.emulateMedia({ forcedColors: "none" });
  const pressed = segments.filter((s) => s.pressed);
  const others = segments.filter((s) => !s.pressed);
  const frames = segments.map((s) => s.frame).join(" | ");
  if (pressed.length !== 1) return `${sel}: ${pressed.length} pressed segments`;
  if (!pressed[0].frame.endsWith("/solid") || others.some((s) => s.frame.endsWith("/solid") || s.frame === pressed[0].frame))
    return `in forced colors the pressed segment of ${sel} is not framed apart: ${frames}`;
  if (segments.some((s) => !s.drawn)) return `in forced colors a segment of ${sel} has no visible border: ${frames}`;
  return null;
};
// Text at 200 %: the date box `band` (a card's stub, the concert head's date) is no band at 100 % and turns into one,
// wider than tall, at 200 %, so that no word of root's text inside `within` breaks mid-word. Returns a problem or null.
const bandAt200 = (p, band, root, within) =>
  p.evaluate(([band, root, within]) => {
    const isBand = () => {
      const r = document.querySelector(band).getBoundingClientRect();
      return r.width > r.height;
    };
    if (isBand()) return `at 100 % ${band} is a band`;
    document.documentElement.style.fontSize = "200%";
    try {
      if (!isBand()) return `at 200 % ${band} is not a band`;
      const walk = document.createTreeWalker(document.querySelector(root), NodeFilter.SHOW_TEXT);
      const range = document.createRange();
      for (let n; (n = walk.nextNode()); ) {
        if (!n.parentElement.closest(within)) continue;
        for (const m of n.data.matchAll(/\S+/g)) {
          range.setStart(n, m.index);
          range.setEnd(n, m.index + m[0].length);
          if (new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size > 1) return `at 200 % « ${m[0]} » breaks mid-word`;
        }
      }
      return null;
    } finally {
      document.documentElement.style.fontSize = "";
    }
  }, [band, root, within]);
// The concert page's head, a card like the list's, light and dark: its date and hour at 4.5:1 on the date column's
// fill (axe skips them: aria-hidden); the column set apart from the head's paper by a fill or a solid border, « Autres »
// included; in forced colors, where fills go, the column keeps its border. Returns a problem or null.
const concertHead = async (p) => {
  for (const colorScheme of ["light", "dark"]) {
    await p.emulateMedia({ colorScheme });
    const problem = await p.$eval(".head", (head) => {
      const lum = (c) => {
        const m = /^rgb\((\d+), (\d+), (\d+)\)$/.exec(c);
        if (!m) throw new Error(`head check: « ${c} » is not an opaque rgb() colour`);
        const [r, g, b] = m.slice(1).map((x) => (x / 255 <= 0.04045 ? x / 255 / 12.92 : ((x / 255 + 0.055) / 1.055) ** 2.4));
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
      };
      const ratio = (a, b) => {
        const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
        return (x + 0.05) / (y + 0.05);
      };
      const date = head.querySelector(".date");
      const [h, d] = [getComputedStyle(head), getComputedStyle(date)];
      if (!/^rgb\(/.test(d.backgroundColor)) return `the date column has no opaque fill (${d.backgroundColor})`;
      for (const e of [date.querySelector(".stub-label"), date.querySelector(".hour")].filter(Boolean)) {
        const r = ratio(getComputedStyle(e).color, d.backgroundColor);
        if (r < 4.5) return `.head ${e.className} is ${r.toFixed(2)}:1 on its column (${getComputedStyle(e).color} on ${d.backgroundColor}), want 4.5:1`;
      }
      const border = d.borderRightStyle === "solid" && parseFloat(d.borderRightWidth) > 0 && d.borderRightColor !== h.backgroundColor;
      return d.backgroundColor === h.backgroundColor && !border ? "the date column has the head's fill and no border of another colour" : null;
    });
    if (problem) {
      await p.emulateMedia({ colorScheme: "light" });
      return `${problem} (${colorScheme})`;
    }
  }
  await p.emulateMedia({ colorScheme: "light", forcedColors: "active" });
  const kept = await p.$eval(".head .date", (d) => {
    const s = getComputedStyle(d);
    return s.borderRightStyle === "solid" && parseFloat(s.borderRightWidth) > 0 && s.borderRightColor !== getComputedStyle(document.body).backgroundColor;
  });
  await p.emulateMedia({ forcedColors: "none" });
  return kept ? null : "in forced colors the head's date column has no border";
};
// goingAgain clears « J'y vais » (by default the first card's), then gives it again, each time until push.js saw the swap.
const goingAgain = async (p, button = "#c1-going") => {
  for (const pressed of ["false", "true"]) {
    const loaded = p.evaluate(() => new Promise((r) => document.addEventListener("htmx:load", r, { once: true })));
    await p.click(button);
    await loaded;
    await p.waitForSelector(`${button}[aria-pressed="${pressed}"]`);
  }
};
let askID; // set by the rate-ask-reload screen's go: the ask's concert
let statusSending; // set by the status-htmx screen's go, a problem with the card's sending state
let catalogueStatus; // set by the catalogue screen's go, which the loop checks only for a 5xx
let errorStatus; // set by the error screen's go, checked by its check
// Set by the group screen's go: Léa's account cookie, signed in to both groups, for the contexts below (a name, once
// claimed, cannot be tapped again).
let leaCookies;
let deviceCode; // set by the device-code screen: the code shown, for the invitation's screens
let codeCache; // set by the device-code screen's go: the code page's Cache-Control
const screens = [
  // Léa joins the second group first, so the list shows « Autres groupes »: the join creates her account, the banner
  // welcomes her once.
  {
    name: "welcome",
    go: async (p) => {
      await p.goto(otherURL);
      await submit(p, '.names button:has-text("Léa")');
      const r = await submit(p, 'button:has-text("Oui, je suis Léa")');
      // Her account now exists: the operator, for /status and the device page's link. Group 2 is this one.
      execFileSync(new URL("../bin/concerts", import.meta.url).pathname, ["set-operator", "2", "Léa"], {
        env: { ...process.env, CONCERTS_DB: demoDB },
        stdio: ["ignore", "ignore", "inherit"],
      });
      return r;
    },
    check: async (p) =>
      (await p.isVisible('.banner:has-text("Bienvenue, Léa"):has-text("réservé à cet appareil") a[href$="/help"]')) ? null : "no banner after the join",
  },
  // Then this group's invitation.
  {
    name: "picker",
    go: (p) => p.goto(groupURL),
    check: (p) => pickerNames(p),
  },
  // Marc holds an account (the demo's members but Léa): his name typed again is locked.
  {
    name: "picker-duplicate",
    go: async (p) => {
      await p.fill("#name", "marc");
      return submit(p, 'button:has-text("Rejoindre")');
    },
    check: async (p) => ((await p.isVisible('#name-error:has-text("Ce nom est pris")')) ? pickerNames(p) : "no « Ce nom est pris »"),
  },
  // A tapped name is asked again before it is locked to this browser.
  {
    name: "picker-confirm",
    go: (p) => submit(p, '.names button:has-text("Léa")'),
    check: async (p) => ((await p.isVisible('h2:has-text("Tu es bien Léa")')) ? null : "no « Tu es bien Léa ? »"),
  },
  {
    name: "group",
    go: async (p) => {
      const r = await submit(p, 'button:has-text("Oui, je suis Léa")');
      leaCookies = await p.context().cookies();
      return r;
    },
    // A card's answer buttons and « Billets » once could paint over the fixed bar at the bottom and take its clicks.
    check: async (p) => {
      // Léa's account was created on the other group: no banner here.
      if (await p.$(".banner")) return "a banner after joining from an existing account";
      if (!(await p.$(`.others a[href="${new URL(otherURL).pathname}"]`))) return "no link to the other group";
      // « Même jour »: the colleagues' outing, its link above the card-wide one.
      if (!(await p.$eval("#c1 .same-day a", (a) => {
        a.scrollIntoView({ block: "center" });
        const r = a.getBoundingClientRect();
        return document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2) === a;
      }).catch(() => false))) return "no « Même jour » link taking its tap on Fontaines";
      await p.evaluate(() => scrollTo(0, 0));
      // The tabs on one row, each 44 px tall at least.
      const rows = await p.$$eval(".tabbar a", (as) => new Set(as.map((a) => a.getBoundingClientRect().top)).size);
      if (rows !== 1) return `at 390 px the tabs take ${rows} rows`;
      const low = await p.$$eval(".tabbar a", (as) => as.length < 3 || as.some((a) => a.getBoundingClientRect().height < 44));
      if (low) return "a tab is under 44 px tall";
      // Forced colors drop the current tab's colour: its Highlight rule must stay, unlike its neighbours'.
      await p.emulateMedia({ forcedColors: "active" });
      const marks = await p.$$eval(".tabbar a", (as) => {
        const canvas = getComputedStyle(document.body).backgroundColor;
        return as.map((a) => {
          const s = getComputedStyle(a);
          const drawn = parseFloat(s.borderTopWidth) > 0 && !["none", "hidden"].includes(s.borderTopStyle);
          return { current: a.hasAttribute("aria-current"), border: drawn ? s.borderTopColor : "none", canvas };
        });
      });
      await p.emulateMedia({ forcedColors: "none" });
      const current = marks.find((m) => m.current);
      if (!current || [current.canvas, "rgba(0, 0, 0, 0)", "none"].includes(current.border) || marks.some((m) => !m.current && m.border === current.border))
        return `in forced colors the current tab has no rule of its own: ${marks.map((m) => m.border).join(" | ")}`;
      // Each label on one line within its tab, at 320 px, and at 200 % text, where the bar wraps instead.
      await p.setViewportSize({ width: 320, height: 844 });
      for (const size of ["", "200%"]) {
        const split = await p.evaluate((size) => {
          document.documentElement.style.fontSize = size;
          try {
            const range = document.createRange();
            for (const a of document.querySelectorAll(".tabbar a")) {
              const label = [...a.childNodes].find((n) => n.nodeType === Node.TEXT_NODE && n.textContent.trim());
              range.selectNodeContents(label);
              const lines = new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size;
              const [t, b] = [range.getBoundingClientRect(), a.getBoundingClientRect()];
              if (lines !== 1 || t.left < b.left - 0.5 || t.right > b.right + 0.5) return `« ${label.textContent} » on ${lines} lines, ${t.left}–${t.right} in ${b.left}–${b.right}`;
            }
            return document.documentElement.scrollWidth > innerWidth ? "the page scrolls horizontally" : null;
          } finally {
            document.documentElement.style.fontSize = "";
          }
        }, size);
        if (split) {
          await p.setViewportSize({ width: 390, height: 844 });
          return `at 320 px${size && ` and ${size} text`}: ${split}`;
        }
      }
      await p.setViewportSize({ width: 390, height: 844 });
      // The header's band spans the viewport, its content aligned with main's column (R2), at 390 and 768 px; its
      // bottom rule stays in forced colors, where the band's fill goes.
      for (const width of [390, 768]) {
        await p.setViewportSize({ width, height: 844 });
        const off = await p.evaluate(() => {
          const top = document.querySelector(".top").getBoundingClientRect();
          const [brand, col] = [document.querySelector(".brand"), getComputedStyle(document.querySelector("main"))];
          const start = document.querySelector("main").getBoundingClientRect().left + parseFloat(col.paddingLeft);
          if (top.left !== 0 || top.right !== document.documentElement.clientWidth) return `spans ${top.left}–${top.right}`;
          const x = brand.getBoundingClientRect().left;
          return Math.abs(x - start) < 1 ? null : `the group's name starts at ${x}, main's column at ${start}`;
        });
        if (off) return `header at ${width} px: ${off}`;
      }
      await p.setViewportSize({ width: 390, height: 844 });
      await p.emulateMedia({ forcedColors: "active" });
      const rule = await p.$eval(".top", (t) => {
        const s = getComputedStyle(t);
        return s.borderBottomStyle === "solid" && parseFloat(s.borderBottomWidth) > 0 && s.borderBottomColor !== getComputedStyle(document.body).backgroundColor;
      });
      await p.emulateMedia({ forcedColors: "none" });
      if (!rule) return "in forced colors the header has no bottom rule";
      // Text at 200 %: the stub turns into a band above the body, whose words no longer break mid-word.
      const at200 = await bandAt200(p, ".card .stub", "#concerts", ".card .body");
      if (at200) return at200;
      // The band's date on its family fill, through axe at 200 %, which the screen loop runs at 100 % only.
      await p.evaluate(axeSource);
      const bandAxe = await p.evaluate(async () => {
        document.documentElement.style.fontSize = "200%";
        try {
          const { violations } = await window.axe.run(".card .stub", { resultTypes: ["violations"] });
          return violations.map((v) => `${v.id} on ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`).join("; ");
        } finally {
          document.documentElement.style.fontSize = "";
        }
      });
      if (bandAxe) return `at 200 % the band stub fails axe: ${bandAxe}`;
      // Each scrolled to 30 px above the screen's bottom, where the tab bar is: the bar takes the tap.
      for (const sel of [".card .answer button", ".card .tickets", ".ask .answer button"]) {
        const hit = await p.$$eval(sel, (bs) => {
          // The ask sits atop the list: pushed below the first screen to meet the bar.
          const ask = bs[0]?.closest(".ask")?.parentElement;
          if (ask) ask.style.marginTop = "100vh";
          try {
            const b = bs.find((b) => b.getBoundingClientRect().top + scrollY > innerHeight);
            if (!b) return null;
            scrollBy(0, b.getBoundingClientRect().top - (innerHeight - 30));
            const r = b.getBoundingClientRect();
            const hit = document.elementFromPoint(r.left + r.width / 2, r.top + 5)?.closest(".tabbar") !== null;
            scrollTo(0, 0);
            return hit;
          } finally {
            if (ask) ask.style.marginTop = "";
          }
        });
        if (hit === null) return `no ${sel} below the first screen`;
        if (!hit) return `${sel} covers the tab bar`;
      }
      // A screen short in rem (large text, landscape) keeps the bar in the page, not fixed over the cards.
      for (const [width, height, want] of [[390, 844, "fixed"], [640, 360, "static"]]) {
        await p.setViewportSize({ width, height });
        const got = await p.$eval(".tabbar", (b) => getComputedStyle(b).position);
        await p.setViewportSize({ width: 390, height: 844 });
        if (got !== want) return `at ${width}x${height} the tab bar is ${got}`;
      }
      // From 48 rem, the bar in the header's row, clear of the group's name and of the icons.
      for (const width of [768, 1280]) {
        await p.setViewportSize({ width, height: 800 });
        const row = await p.evaluate(() => {
          const [top, brand, me, ...tabs] = [".top", ".top > :first-child", ".me", ".tabbar a:first-child", ".tabbar a:last-child"].map((s) =>
            document.querySelector(s).getBoundingClientRect(),
          );
          const [first, last] = tabs;
          if (first.top < top.top || first.bottom > top.bottom + 1) return `the bar spans ${first.top}–${first.bottom}, the header ${top.top}–${top.bottom}`;
          if (brand.right > first.left) return `the group's name ends at ${brand.right}, under the tabs from ${first.left}`;
          return last.right > me.left ? `the tabs end at ${last.right}, under the icons from ${me.left}` : null;
        });
        await p.setViewportSize({ width: 390, height: 844 });
        if (row) return `at ${width} px ${row}`;
      }
      // « Billets » once spilled onto the line below: a tap on the genre opened the ticketing site.
      const spill = await p.$$eval(".card:has(.tickets):has(.genre)", (cs) => {
        if (!cs.length) return "no card with « Billets » and a genre";
        for (const c of cs) {
          c.scrollIntoView({ block: "center" });
          const t = c.querySelector(".tickets").getBoundingClientRect();
          const g = c.querySelector(".genre").getBoundingClientRect();
          if (t.height < 24) return `${c.id}: « Billets » is ${t.height} px tall`;
          for (const y of [g.top + 1, g.top + g.height / 2]) {
            if (document.elementFromPoint(t.left + t.width / 2, y)?.closest(".tickets")) return `${c.id}: a tap on the genre opens the ticketing site`;
          }
        }
        return null;
      });
      if (spill) return spill;
      // The strip's answers on one line; a card's status lines flow on shared lines.
      const oneLine = await p.$$eval(".card .strip", (ss) =>
        ss.every((s) => new Set([...s.querySelectorAll("button")].map((b) => b.getBoundingClientRect().top)).size === 1),
      );
      if (!oneLine) return "at 390 px a strip's answers wrap";
      const shared = await p.$$eval(".card .who-list", (ls) =>
        ls.some((l) => {
          const [a, b] = [...l.querySelectorAll(".who")].map((w) => w.getBoundingClientRect().top);
          return b !== undefined && a === b;
        }),
      );
      return shared ? null : "at 390 px no card has two status lines on one line";
    },
  },
  // « Quoi de neuf » behind the bell: the dot shows on the main screen until /news is seen.
  {
    name: "news",
    go: async (p) => {
      if (!(await bellDot(p))) throw new Error("news: no dot on the main screen's first load");
      return submit(p, "a.bell");
    },
    check: async (p) => {
      const levels = await p.$$eval("main :is(h1, h2, h3, h4)", (hs) => hs.map((h) => Number(h.tagName[1])));
      if (levels[0] !== 1 || levels.some((l, i) => i > 0 && l > levels[i - 1] + 1)) return `heading levels ${levels}`;
      for (const h of ["Bientôt", "Cette semaine"]) if (!(await p.$(`h2:text-is("${h}")`))) return `no « ${h} »`;
      if (!(await p.$("[aria-labelledby=week-title] .panel h3"))) return "« Cette semaine » is empty";
      if ((await p.$$('[aria-labelledby="soon-title"] .answer button')).length < 2) return "« Bientôt » lacks its answer buttons";
      // A block per concert: its artist, why it is there, its status lines.
      const yuksek = await p.$$eval("[aria-labelledby=week-title] .panel", (ps) =>
        ps
          .filter((b) => b.querySelector("h3 a").textContent === "Yuksek")
          .map((b) => ({ text: b.textContent.replace(/\s+/g, " "), lines: b.querySelectorAll(".who").length })),
      );
      if (yuksek.length !== 1) return `${yuksek.length} Yuksek blocks in « Cette semaine »`;
      if (!yuksek[0].text.includes("Tom a des places en trop")) return `no spare places in « Cette semaine »: ${yuksek[0].text}`;
      if (!yuksek[0].lines) return "the Yuksek block lacks its status lines";
      if (!(await p.$('[aria-labelledby="soon-title"] [role=group] .legend:text-is("Tu y vas\u202f?")'))) return "« Bientôt » does not ask « Tu y vas ? »";
      // « J'y vais » from « Bientôt » swaps the block's buttons and says it; « Ça m'intéresse » puts it back.
      for (const label of ["J'y vais", "Ça m'intéresse"]) {
        const button = p.locator(`[aria-labelledby="soon-title"] .panel button:has-text("${label}")`).first();
        const id = await button.getAttribute("id");
        await button.click();
        const swapped = await p
          .waitForFunction((id) => document.getElementById(id)?.getAttribute("aria-pressed") === "true", id, { timeout: 2000 })
          .then(() => true, () => false);
        if (!swapped) return `« ${label} » from « Bientôt » was not swapped in`;
        if (!(await p.textContent("#answer-status")).includes(label)) return `« ${label} » from « Bientôt » was not said`;
      }
      // The header's magnifier, « + » and gear on one line at 320 px, text at 100 and 200 %.
      for (const size of ["", "200%"]) {
        await p.setViewportSize({ width: 320, height: 844 });
        const header = await p.$eval(".me", (me, size) => {
          document.documentElement.style.fontSize = size;
          const mids = [...me.children].map((e) => {
            const r = e.getBoundingClientRect();
            return r.top + r.height / 2;
          });
          const wide = me.getBoundingClientRect().right > document.documentElement.clientWidth;
          document.documentElement.style.fontSize = "";
          return { icons: mids.length, oneLine: Math.max(...mids) - Math.min(...mids) < 4, wide };
        }, size);
        await p.setViewportSize({ width: 390, height: 844 });
        const at = `at 320 px${size && `, text at ${size}`}`;
        if (header.icons !== 3 || !header.oneLine) return `${at} the header's ${header.icons} icons (want 3) wrap`;
        if (header.wide) return `${at} the header's icons leave the screen`;
      }
      // Back to the main screen, its cached page included: no dot.
      await p.goBack();
      if (await bellDot(p)) return "dot still shown after « Quoi de neuf » and back";
      // Another member answers an upcoming concert, in a browser of their own: the dot is back.
      const id = await p.$$eval(".card", (cs) => cs.find((c) => !c.closest(".past"))?.id.slice(1));
      if (!id) return "no upcoming card on the main screen";
      const paul = await browser.newContext();
      const mp = await paul.newPage();
      await mp.goto(groupURL);
      // A newcomer: the demo's other members hold accounts of their own.
      await mp.fill("#name", "Paul");
      await submit(mp, 'button:has-text("Rejoindre")');
      const path = `${new URL(groupURL).pathname}/concerts/${id}/status`;
      const answered = await mp.evaluate(
        (path) => fetch(path, { method: "POST", body: new URLSearchParams({ status: "interested" }) }).then((r) => r.ok),
        path,
      );
      const paulCookies = await paul.cookies();
      await paul.close();
      if (!answered) return `Paul's answer to concert ${id} failed`;
      await p.goto(groupURL);
      const back = await bellDot(p);
      // Léa's other device, its storage empty: the dot until « Quoi de neuf » is seen on any of them.
      const otherDevice = async () => {
        const ctx = await browser.newContext({ storageState: { cookies: await p.context().cookies(), origins: [] } });
        const op = await ctx.newPage();
        await op.goto(groupURL);
        const dot = await bellDot(op);
        await ctx.close();
        return dot;
      };
      const before = await otherDevice();
      await p.goto(`${groupURL}/news`);
      if (!back) return "no dot after another member answered";
      if (!before) return "no dot on another device before « Quoi de neuf »";
      // Paul's answer at least (an event in an earlier look's own second may be dotted too: see below).
      if (!(await p.$("[aria-labelledby=week-title] .new-dot"))) return "« Quoi de neuf » does not dot Paul's answer";
      // Seen up to the last elapsed second only: reload until the page counts Paul's answer as seen.
      for (let i = 0; ; i++) {
        const { latest, upTo } = await p.$eval(".bell", (b) => ({ latest: b.dataset.latest, upTo: b.dataset.upTo }));
        if (upTo >= latest) break;
        if (i === 20) return `« Quoi de neuf » never counts its news as seen (up to ${upTo}, latest ${latest})`;
        await p.waitForTimeout(100);
        await p.reload();
      }
      if (await otherDevice()) return "dot on another device after « Quoi de neuf »";
      await p.reload();
      if (await p.$(".new-dot")) return "dots left on « Quoi de neuf » once seen";
      // What Léa saw says nothing of Paul's news (his own answer, the newest, is not one of them): Paul signed in
      // on this phone, its storage kept, sees the dot.
      const phone = await browser.newContext({ storageState: { cookies: paulCookies, origins: (await p.context().storageState()).origins } });
      const pp = await phone.newPage();
      await pp.goto(groupURL);
      const paulDot = await bellDot(pp);
      await phone.close();
      await p.goto(`${groupURL}/news`);
      return paulDot ? null : "no dot for the next member on this phone";
    },
  },
  // A tip, on the other group's list, which has no ask: two « J'y vais » to come, no calendar feed yet. The offer
  // after « J'y vais » hides it.
  {
    name: "tip",
    go: (p) => p.goto(otherURL),
    check: async (p) => {
      const tip = 'form.banner:has-text("Mets tes sorties dans ton agenda")';
      if (!(await p.isVisible(tip))) return "no tip";
      await goingAgain(p, '.card [name="status"][id$="-going"]');
      if (!(await p.waitForSelector("[data-push-offer]:visible", { timeout: 2000 }).catch(() => null))) return "no offer after « J'y vais »";
      if (await p.isVisible(tip)) return "the tip stays with the offer";
      await p.evaluate(() => localStorage.removeItem("pushOffers"));
      await p.goto(otherURL);
      return (await p.isVisible(tip)) ? null : "the tip does not come back the same day";
    },
  },
  // Closed from the keyboard: gone, also at the next visit, the focus on the list.
  {
    name: "tip-closed",
    go: async (p) => {
      await p.focus('form.banner [name="close"]');
      await p.keyboard.press("Enter");
      await p.waitForSelector("form.banner", { state: "detached" });
      return null;
    },
    check: async (p) => {
      if (!(await focusOn(p, "concerts"))) return "the focus is not on the list";
      await p.goto(otherURL);
      return (await p.$("form.banner")) ? "the tip is back" : null;
    },
  },
  // « Mon agenda » on « Réglages »: off at first (the demo seeds no feed), on here; the feed answers,
  // and « Nouvelle adresse » replaces it, the focus on the section's heading.
  {
    name: "agenda",
    go: async (p) => {
      await p.goto(`${groupURL}/settings`);
      return submit(p, 'button:has-text("Mettre mes sorties dans mon agenda")');
    },
    check: async (p) => {
      const feed = () => p.inputValue("#agenda-url");
      const first = await feed();
      if (!first.endsWith("/concerts.ics")) return `the address « ${first} » does not end in /concerts.ics`;
      // Fetched from this server, whatever host the demo's base URL names.
      const r = await p.request.get(new URL(new URL(first).pathname, groupURL).href);
      if (r.status() !== 200 || !r.headers()["content-type"]?.startsWith("text/calendar")) return `feed: HTTP ${r.status()} ${r.headers()["content-type"]}`;
      if (!(await r.text()).includes("BEGIN:VEVENT")) return "the feed holds no concert";
      if (!(await focusOn(p, "agenda"))) return "the focus is not on « Mon agenda » after creating it";
      if (await p.isVisible("[aria-labelledby=agenda] .banner")) return "« Nouvelle adresse créée. » after the first address";
      await submit(p, 'button:has-text("Nouvelle adresse")');
      if ((await feed()) === first) return "« Nouvelle adresse » kept the address";
      if (!(await p.isVisible('[aria-labelledby=agenda] .banner:has-text("Nouvelle adresse créée.")'))) return "no « Nouvelle adresse créée. »";
      return (await focusOn(p, "agenda")) ? null : "the focus is not on « Mon agenda » after a new address";
    },
  },
  // « Notifications sur cet appareil » (push.js, on « Réglages »), PushManager stubbed by stubPush below.
  {
    name: "push-off",
    go: async (p) => {
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector("[data-push-on]:visible");
      return null;
    },
    // Off: « Activer » in the first screen of a phone, under « tu es Léa ».
    check: async (p) => {
      if ((await p.$eval("[data-push-on]", (b) => b.getBoundingClientRect().bottom)) > 844) return "« Activer » is below the first 844 px";
      return null;
    },
  },
  {
    name: "push-on",
    go: async (p) => {
      await p.click("[data-push-on]");
      // Léa's two groups, both with their link in this browser.
      await p.waitForSelector('#push [role=status]:has-text("Activées pour Les copains du concert et Les collègues.")');
      if (await p.isVisible("[data-push-on]")) throw new Error("push-on: « Activer » still shown");
      // A first notification shows at once, as proof this phone displays them.
      await p.waitForFunction(async () => {
        const reg = await navigator.serviceWorker.getRegistration("/");
        return (await reg.getNotifications()).some((n) => n.body === "Notifications activées sur cet appareil.");
      });
      return null;
    },
    // Unticking a kind saves it (htmx), says so, and the reloaded page shows it; then the scopes.
    check: async (p) => {
      if (!(await p.isChecked('#push input[value="activity"]:enabled'))) return "« Activités sur mes sorties » not on by default";
      if (!(await p.isVisible("#push-todo"))) return "no « On te prévient toujours » once on";
      const tick = async (value, on) => {
        const saved = p.waitForResponse((r) => r.url().endsWith("/push/kinds") && r.status() === 204);
        await p.setChecked(`#push input[value="${value}"]:enabled`, on);
        await saved;
        await p.waitForSelector('#push [role=status]:text-is("Enregistré.")');
        await p.evaluate(() => (document.querySelector("#push [role=status]").textContent = ""));
      };
      await tick("added", false);
      await tick("activity", false);
      await tick("activity", true);
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector("[data-push-off]:visible");
      if (await p.isChecked('#push input[value="added"]:enabled')) return "the unticked kind was not saved";
      // The main screen, without the settings, still re-posts the subscription for whoever is picked here.
      const refresh = p
        .waitForRequest((r) => r.method() === "POST" && r.url().endsWith("/push") && r.postData()?.includes("refresh=1"), { timeout: 2000 })
        .then(() => true, () => false);
      await p.goto(groupURL);
      if (!(await refresh)) return "the main screen does not re-post the subscription";
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector("[data-push-off]:visible");
      if (await p.isChecked('#push input[value="added"]:enabled')) return "Léa's kinds were lost on the way";
      // Two groups: this one follows the account's kinds, shown under « Comme mes autres groupes ».
      if (!(await p.isChecked('#push input[name=scope][value="account"]'))) return "« Comme mes autres groupes » not checked";
      if (!(await p.isVisible('#push legend:has-text("S\'applique aussi à Les collègues")'))) return "no « S'applique aussi à Les collègues »";
      const scope = async (value) => {
        const saved = p.waitForResponse((r) => r.url().endsWith("/push/kinds") && r.status() === 204);
        await p.check(`#push input[name=scope][value="${value}"]`);
        await saved;
        await p.waitForSelector('#push [role=status]:text-is("Enregistré.")');
      };
      await scope("none");
      if (await p.isVisible('#push input[value="activity"]')) return "kinds shown under « Rien »";
      if (await p.isVisible("#push-todo")) return "« On te prévient toujours » shown under « Rien »";
      // Saved, then loaded: the sentence is hidden from the start, not once push.js runs.
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector("[data-push-off]:visible");
      if (await p.isVisible("#push-todo")) return "« On te prévient toujours » shown under a saved « Rien »";
      await scope("group");
      if (!(await p.isVisible("#push-todo"))) return "« On te prévient toujours » not back with « Réglages à part »";
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector("[data-push-off]:visible");
      if (!(await p.isChecked('#push input[name=scope][value="group"]'))) return "« Réglages à part » not saved";
      if (!(await p.isChecked('#push input[value="activity"]:enabled'))) return "« Réglages à part » did not start from the account's kinds";
      await scope("account");
      await p.goto(groupURL);
      return null;
    },
  },
  // On, in two groups: the scopes, the kinds under « Comme mes autres groupes », for axe and the screenshots.
  {
    name: "push-scope",
    go: async (p) => {
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector("[data-push-off]:visible");
      return null;
    },
  },
  {
    name: "push-denied",
    go: async (p) => {
      await p.evaluate(() => localStorage.setItem("pushStub", "denied"));
      await p.goto(`${groupURL}/settings`);
      await p.click("[data-push-off]");
      await p.waitForSelector('#push [role=status]:has-text("désactivées")');
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector('#push [role=status]:has-text("bloquées")');
      if (await p.isVisible("[data-push-on]")) throw new Error("push-denied: « Activer » shown");
      return null;
    },
  },
  {
    name: "push-ios",
    go: async (p) => {
      await p.evaluate(() => localStorage.setItem("pushStub", "ios"));
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector('#push [role=status]:has-text("Partager")');
      if (await p.isVisible("[data-push-on]")) throw new Error("push-ios: « Activer » shown");
      if (!(await p.$('link[rel=manifest][href$="/manifest.webmanifest"]'))) throw new Error("push-ios: no manifest to add the app with");
      return null;
    },
    check: async (p) => {
      await p.evaluate(() => localStorage.removeItem("pushStub"));
      await p.goto(groupURL);
      return null;
    },
  },
  {
    name: "status-htmx",
    go: async (p) => {
      statusSending = await sending(p, {
        click: "#c1-going",
        form: "#c1 .mine:not(.rating, .spare)",
        ring: "#c1-going",
        url: "**/concerts/*/status",
        still: true,
        release: (route) => route.continue(),
      });
      await p.waitForSelector('#c1-going[aria-pressed="true"]');
      return null;
    },
    // The block names me « toi »; the status region, read out alone, still names the concert and the answer.
    check: async (p) => {
      if (statusSending) return statusSending;
      const artist = await p.textContent("#c1 .artist a");
      // This browser is off since push-denied: the eve's reminder is offered, and the status region says so after the answer.
      if (!(await p.waitForSelector("#c1 [data-push-offer]:visible", { timeout: 2000 }).catch(() => null))) return "no « Te rappeler la veille ? » after « J'y vais »";
      const said = await p.textContent("#answer-status[role=status]");
      if (!said.startsWith(`${artist} : J'y vais. Même jour : Soirée jeux, 19 h (Les collègues), tu y vas. Te rappeler la veille`)) return `status region says « ${said} »`;
      const line = await p.textContent("#c1 .who-going");
      if (!line.endsWith(", toi")) return `the going line says « ${line} »`;
      // Six going (the demo's five and me): five discs, mine the fifth, then « +1 », in the line at 320 px and with text at 200 %.
      const discs = await p.$$eval("#c1 .who-going .disc", (ds) => ds.map((d) => d.textContent + (d.matches(".disc-me") ? "*" : "")));
      if (discs.length !== 6 || !discs[4].endsWith("*") || discs[5] !== "+1") return `the going line's discs are ${discs.join(" ")}`;
      for (const [width, size] of [[320, ""], [390, "200%"]]) {
        await p.setViewportSize({ width, height: 844 });
        const out = await p.$eval("#c1", (c, size) => {
          document.documentElement.style.fontSize = size;
          const card = c.getBoundingClientRect();
          const out = [...c.querySelectorAll(".who-going .disc")].some((d) => d.getBoundingClientRect().right > card.right);
          document.documentElement.style.fontSize = "";
          return out;
        }, size);
        await p.setViewportSize({ width: 390, height: 844 });
        if (out) return `at ${width} px${size && `, text at ${size}`}, the discs overflow the card`;
      }
      await p.emulateMedia({ forcedColors: "active" });
      await p.$eval("#c1", (c) => c.scrollIntoView({ block: "center" }));
      await p.screenshot({ path: `${shotsDir}/status-htmx-forced.png`, animations: "disabled" });
      await p.emulateMedia({ forcedColors: "none" });
      const framed = await forcedFrames(p, "#c1 .mine:not(.rating) .answer");
      if (framed) return framed;
      // Two quick taps on a slow network: the last one wins, on screen and on the server (htmx's default queued
      // it behind the first, then lost it with the form the first swapped out; aborting the first let it reach the
      // server after the second). From « J'y vais », « Ça m'intéresse » is held, then « J'y vais » clears.
      let hold;
      const held = new Promise((resolve) => (hold = resolve));
      await p.route("**/concerts/*/status", (route) => hold(route), { times: 1 });
      await p.click("#c1-interested");
      const first = await Promise.race([held, new Promise((resolve) => setTimeout(resolve, 5000))]);
      if (!first) return "no request within 5 s of « Ça m'intéresse »";
      const second = p.waitForResponse((r) => r.url().includes("/status") && r.request() !== first.request());
      await p.click("#c1-going");
      await first.continue();
      await first.request().response();
      await second;
      await p.waitForFunction(() => !document.querySelector(".htmx-request, .htmx-swapping, .htmx-settling"));
      const pressed = () => p.$$eval("#c1 .mine:not(.rating) button[aria-pressed=true]", (bs) => bs.map((b) => b.id).join(" "));
      const shown = await pressed();
      await p.reload();
      const saved = await pressed();
      await p.click("#c1-going");
      await p.waitForSelector('#c1-going[aria-pressed="true"]');
      if (shown || saved) return `after « Ça m'intéresse » then « J'y vais » (clear), pressed on screen: « ${shown} », after reload: « ${saved} »`;
      return null;
    },
  },
  {
    // « Activer » in the offer: on, with the member's kinds and a link to choose them; then off again from « Réglages ».
    name: "push-offer",
    go: async (p) => {
      await p.click("#c1 [data-push-offer-on]");
      // Its hidden half already holds the text: wait for it shown, which push.js does just before the focus.
      await p.waitForSelector('#c1 [data-push-offer] > span:last-child:visible:has-text("Notifications activées")');
      return null;
    },
    check: async (p) => {
      if (!(await p.evaluate(() => document.activeElement?.matches("[data-push-offer]")))) return "focus is not on the offer";
      if (!(await p.$('#c1 [data-push-offer] a[href$="/settings#push"]'))) return "no « Choisir quoi recevoir »";
      const said = await p.textContent("#answer-status[role=status]");
      if (!said.startsWith("Notifications activées")) return `status region says « ${said} »`;
      await p.goto(`${groupURL}/settings`);
      await p.click("[data-push-off]");
      await p.waitForSelector('#push [role=status]:has-text("désactivées")');
      // Blocked, or shown on 3 visits already, iPhone Safari too: no offer.
      for (const [stub, offers] of [["denied", null], [null, "3"], ["ios", "3"]]) {
        await p.evaluate(([stub, offers]) => {
          if (stub) localStorage.setItem("pushStub", stub);
          if (offers) localStorage.setItem("pushOffers", offers);
        }, [stub, offers]);
        await p.goto(groupURL);
        await goingAgain(p);
        await p.evaluate(() => localStorage.removeItem("pushStub"));
        if (await p.isVisible("#c1 [data-push-offer]")) return `an offer with ${stub ?? "no stub"}, ${offers ?? 0} showings`;
      }
      // iPhone Safari: how to install the app instead, heard too.
      await p.evaluate(() => (localStorage.setItem("pushStub", "ios"), localStorage.removeItem("pushOffers")));
      await p.goto(groupURL);
      await goingAgain(p);
      await p.evaluate(() => localStorage.removeItem("pushStub"));
      if (!(await p.isVisible('#c1 [data-push-offer="ios"] a[href$="/help#install"]'))) return "no « Comment faire » on an iPhone";
      if (await p.isVisible("#c1 [data-push-offer-on]")) return "« Activer » on an iPhone outside the app";
      const ios = await p.textContent("#answer-status[role=status]");
      if (!ios.includes("J'y vais.") || !ios.includes("Comment faire")) return `on an iPhone, the status region says « ${ios} »`;
      await p.locator("#c1").screenshot({ path: `${shotsDir}/push-offer-ios.png`, animations: "disabled" });
      // Off and on in one visit: one showing; the status region holds the answer and the offer.
      await p.evaluate(() => localStorage.setItem("pushOffers", "0"));
      await p.goto(groupURL);
      await goingAgain(p);
      await goingAgain(p);
      const count = await p.evaluate(() => localStorage.getItem("pushOffers"));
      if (count !== "1") return `${count} showings counted in one visit`;
      if (!(await p.isVisible("#c1 [data-push-offer]"))) return "no offer after « J'y vais »";
      const both = await p.textContent("#answer-status[role=status]");
      if (!both.includes("J'y vais.") || !both.includes("est sous tes réponses")) return `status region says « ${both} »`;
      await p.evaluate(() => localStorage.removeItem("pushOffers"));
      return null;
    },
  },
  {
    name: "past-open",
    go: async (p) => {
      await p.click(".past summary");
      return null;
    },
  },
  {
    // Air (4): Léa went, Sam rated; ratings never cover « J'y étais » (they once overlapped), pressed one filled and
    // labelled, which at 390 px sends them below « J'y étais »; at 320 and 390 px, text at 100 and 200 %, laid out as
    // the concert page's, and framed apart in forced colors.
    name: "rate-htmx",
    go: async (p) => {
      await p.click("#c4-liked");
      await p.waitForSelector('#c4-liked[aria-pressed="true"]');
      return null;
    },
    check: async (p) => {
      if (!(await focusOn(p, "c4-liked"))) return "focus left the pressed rating button";
      const lines = await p.$$eval("#c4 .who", (ws) => ws.map((w) => w.textContent));
      if (!lines.some((l) => l.startsWith("A aimé") && l.endsWith("toi"))) return "no « A aimé » line with « toi »";
      const fill = await p.$eval("#c4-liked", (b) => getComputedStyle(b).backgroundColor);
      if (fill === "rgba(0, 0, 0, 0)") return "the pressed rating has no fill";
      await p.setViewportSize({ width: 320, height: 844 });
      const wide = await p.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
      await p.setViewportSize({ width: 390, height: 844 });
      if (wide) return "at 320 px the page scrolls horizontally";
      for (const width of [320, 390]) {
        for (const size of ["", "200%"]) {
          await p.setViewportSize({ width, height: 844 });
          const covered = await p.$eval("#c4", (c, size) => {
            document.documentElement.style.fontSize = size;
            const a = c.querySelector(".mine:not(.rating) .answer").getBoundingClientRect();
            const b = c.querySelector(".rating .answer").getBoundingClientRect();
            document.documentElement.style.fontSize = "";
            return a.right > b.left && b.right > a.left && a.bottom > b.top && b.bottom > a.top;
          }, size);
          await p.setViewportSize({ width: 390, height: 844 });
          if (covered) return `at ${width} px${size && `, text at ${size}`}, the ratings cover « J'y étais »`;
        }
      }
      const rows = (await forcedFrames(p, "#c4 .rating .answer")) ?? (await ratingRows(p, "#c4 .rating .answer"));
      if (rows) return rows;
      const width = (sel) => p.$eval(sel, (l) => l.getBoundingClientRect().width);
      const label = await width("#c4-liked .label");
      const other = await width("#c4-loved .label");
      if (other > 1) return "an unpressed rating shows its word";
      return label > 1 ? null : "the pressed rating's word is hidden";
    },
  },
  {
    // « Alors, Clara Ysé hier ? »: rated from the ask, worded ratings as on the concert page, the question on its own row.
    name: "rate-ask",
    go: async (p) => {
      await p.click('.ask button:has-text("J\'ai aimé")');
      await p.waitForSelector('.ask button[aria-pressed="true"]');
      return null;
    },
    check: async (p) => {
      const said = await p.textContent("#answer-status[role=status]");
      if (!said.startsWith("Noté")) return `status region says « ${said} »`;
      const legend = await p.$eval(".ask .rating .answer", (g) => g.querySelector(".legend").getBoundingClientRect().bottom <= g.querySelector("button").getBoundingClientRect().top);
      if (!legend) return "the ask's question shares a row with its buttons";
      return (await forcedFrames(p, ".ask .rating .answer")) ?? ratingRows(p, ".ask .rating .answer");
    },
  },
  {
    // Rated, the ask is gone on the next load; cleared again, so it stays for later screens and the page weight.
    name: "rate-ask-reload",
    go: async (p) => {
      askID = (await p.$eval(".ask button", (b) => b.id)).match(/^a(\d+)-/)[1];
      return p.reload();
    },
    check: async (p) => {
      const gone = !(await p.$(".ask"));
      await p.evaluate(async ([base, id]) => {
        await fetch(`${base}/concerts/${id}/rating`, { method: "POST", body: new URLSearchParams({ rating: "" }) });
      }, [new URL(groupURL).pathname, askID]);
      return gone ? null : "the ask is still there after its rating";
    },
  },
  {
    name: "concert-past",
    go: (p) => p.goto(`${groupURL}/concerts/4`),
    check: async (p) => (await forcedFrames(p, ".ticket .rating .answer")) ?? ratingRows(p, ".rating .answer"),
  },
  {
    // A stale tab rates Air after « Ça m'intéresse » elsewhere: the refusal (once over the names) goes below the strip.
    name: "rate-refused",
    go: async (p) => {
      await p.goto(`${groupURL}?past=all`);
      await p.evaluate(async (base) => {
        await fetch(`${base}/concerts/4/status`, { method: "POST", body: new URLSearchParams({ status: "interested" }) });
      }, new URL(groupURL).pathname);
      await p.click("#c4-liked");
      await p.waitForSelector("#c4 .note");
      return null;
    },
    check: async (p) => {
      if ((await p.evaluate(() => document.activeElement?.className)) !== "note") return "focus is not on the reason";
      for (const width of [390, 768]) {
        await p.setViewportSize({ width, height: 844 });
        const below = await p.$eval("#c4", (c) => {
          const above = c.querySelector(".strip") ?? c.querySelector(".who-list");
          return c.querySelector(".note").getBoundingClientRect().top >= above.getBoundingClientRect().bottom;
        });
        await p.setViewportSize({ width: 390, height: 844 });
        if (!below) return `at ${width} px the reason is not below the answers and names`;
      }
      return null;
    },
  },
  { name: "mine", go: (p) => p.goto(`${groupURL}/mine`) },
  // « À l'affiche »: the demo's upcoming imports, answered or not, a long artist, venue and genre among them.
  {
    name: "affiche",
    go: (p) => p.goto(`${groupURL}/listings`),
    // The list's tickets, members' concerts among the announced ones, both answers, status lines on an answered one, one « Nouvelle » (axe
    // checks its contrast); the demo's long artist, venue and genre must not widen the page at 320 px either.
    check: async (p) => {
      const cards = await p.$$eval(".card", (cs) =>
        cs.map((c) => ({
          answers: c.querySelectorAll(".answer button").length,
          source: c.querySelector(".announced")?.textContent.startsWith("annoncée par ") ?? false,
          lines: c.querySelectorAll(".who").length,
        })),
      );
      if (!cards.length) return "no ticket";
      if (cards.some((c) => c.answers !== 2)) return "a ticket lacks one of its two answers";
      if (!cards.some((c) => !c.source)) return "no member's concert among the announced ones";
      if (!cards.some((c) => c.source)) return "no ticket with « annoncée par »";
      if (!cards.some((c) => c.lines)) return "no answered import with its status lines";
      if ((await p.$$(".card .artist .tag.accent")).length !== 1) return "not one « Nouvelle » tag";
      if (!(await p.$(".card .genre"))) return "no genre line";
      // One card per genre family, so axe and the colour check below see every stub fill. Not per kind tone (fam-kN),
      // picked by a hash of a member's genre: the colour check reads those from the stylesheet.
      const fams = await p.$$eval(".card .stub", (ss) => ss.flatMap((s) => [...s.classList].filter((c) => c.startsWith("fam-"))));
      for (const f of (await cssNames(p)).families.filter((f) => !/^k\d+$/.test(f))) {
        if (!fams.includes(`fam-${f}`)) return `no card in fam-${f}`;
      }
      // Scrolled to the end, the footer's last link and the last card's answers clear the fixed tab bar.
      const ends = await p.evaluate(() => {
        scrollTo(0, document.documentElement.scrollHeight);
        try {
          const answers = [...document.querySelectorAll(".card .answer button")].filter((b) => b.checkVisibility());
          for (const e of [document.querySelector(".foot a:last-child"), answers.at(-1)]) {
            const r = e.getBoundingClientRect();
            if (document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2) !== e && !e.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)))
              return `« ${e.textContent.trim()} » is covered`;
          }
          return null;
        } finally {
          scrollTo(0, 0);
        }
      });
      if (ends) return `scrolled to the end, ${ends}`;
      await p.setViewportSize({ width: 320, height: 844 });
      const wide = await p.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
      await p.setViewportSize({ width: 390, height: 844 });
      return wide ? "at 320 px the page scrolls horizontally" : null;
    },
  },
  {
    // Opened from the header: the field has the focus, nothing is listed.
    name: "search",
    go: (p) => submit(p, ".me .search"),
    check: async (p) => {
      if (!(await focusOn(p, "q"))) return "focus is not in the field";
      if (await p.$(".card")) return "cards without a search";
      // The name's link is no wider than the name: a tap beside it stays on the page.
      const spare = await p.evaluate(() => {
        const range = document.createRange();
        const brand = document.querySelector("a.brand");
        brand.textContent = "Amis";
        range.selectNodeContents(brand);
        return brand.getBoundingClientRect().width - range.getBoundingClientRect().width;
      });
      await p.reload();
      if (spare > 1) return `the group's link is ${spare} px wider than its name`;
      return (await p.textContent("#search-status")) === "" ? null : "a status without a search";
    },
  },
  {
    // Typed, one key at a time: the results follow, the field keeps the focus and its text, the status its node.
    name: "search-typed",
    go: async (p) => {
      await p.$eval("#search-status", (e) => (e.kept = true));
      await p.locator("#q").pressSequentially("pom");
      await p.waitForSelector("#results .card");
      return null;
    },
    check: async (p) => {
      const names = await p.$$eval("#results .artist a", (as) => as.map((a) => a.textContent));
      if (names.length < 2 || names.some((n) => !/pom/i.test(n))) return `results for « pom »: ${names.join(", ")}`;
      const got = await p.evaluate(() => ({ focus: document.activeElement.id, text: q.value, url: location.search, kept: document.getElementById("search-status").kept }));
      if (JSON.stringify(got) !== JSON.stringify({ focus: "q", text: "pom", url: "?q=pom", kept: true })) return `after typing: ${JSON.stringify(got)}`;
      const status = () => p.textContent("#search-status");
      if (!/sorties trouvées pour .*pom/.test(await status())) return `status « ${await status()} »`;
      // An answer on a swapped-in card is said; pressed again, it is taken back.
      const button = p.locator("#results .card button:has-text(\"J'y vais\")").first();
      const before = await button.getAttribute("aria-pressed");
      const id = await button.getAttribute("id");
      for (const want of [before === "true" ? "false" : "true", before]) {
        await p.click(`#${id}`);
        await p.waitForSelector(`#${id}[aria-pressed="${want}"]`);
        if (!(await p.textContent("#answer-status")).startsWith("Pomme")) return "an answer in the results is not said";
      }
      // Results asked for before an answer and landing after it, which would show it undone, are asked for again.
      let hold;
      const held = new Promise((resolve) => (hold = resolve));
      await p.route("**/search?*", async (r) => hold([r, await r.fetch()]), { times: 1 });
      await p.fill("#q", "pomm");
      const [route, response] = await held;
      const flipped = before === "true" ? "false" : "true";
      await p.click(`#${id}`);
      await p.waitForSelector(`#${id}[aria-pressed="${flipped}"]`);
      await route.fulfill({ response });
      await p.waitForFunction(() => /pomm\W+$/.test(document.getElementById("search-status").textContent));
      if ((await p.getAttribute(`#${id}`, "aria-pressed")) !== flipped) return "results asked for before an answer show it undone";
      await p.click(`#${id}`);
      await p.waitForSelector(`#${id}[aria-pressed="${before}"]`);
      // A lost connection: the results left name the text they are for.
      const lost = p.waitForEvent("requestfailed");
      await p.route("**/search?*", (r) => r.abort(), { times: 1 });
      await p.locator("#q").pressSequentially("x");
      await lost;
      if (!/pomm\W+$/.test(await status())) return `after a failed request, status « ${await status()} »`;
      // Cleared: the hint again, nothing in the status; then « pom » for the screen's checks.
      await p.fill("#q", "");
      await p.waitForSelector("#results .hint");
      if ((await status()) !== "") return `cleared, status « ${await status()} »`;
      await p.fill("#q", "pom");
      await p.waitForSelector("#results .card");
      return null;
    },
  },
  {
    name: "search-nothing",
    go: (p) => p.goto(`${groupURL}/search?q=${"introuvable".repeat(9)}`),
    check: async (p) => {
      if (!(await p.$('#results a.button[href*="/concerts/new?artist=introuvable"]'))) return "no « Ajouter une sortie » with the name";
      for (const size of ["", "200%"]) {
        await p.setViewportSize({ width: 320, height: 844 });
        const wide = await p.evaluate((size) => {
          document.documentElement.style.fontSize = size;
          const wide = document.querySelector("main").scrollWidth > document.querySelector("main").clientWidth;
          document.documentElement.style.fontSize = "";
          return wide;
        }, size);
        await p.setViewportSize({ width: 390, height: 844 });
        if (wide) return `at 320 px${size && `, text at ${size}`}, a long search widens the page`;
      }
      return null;
    },
  },
  {
    name: "affiche-nouveau",
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      return submit(p, ".filter.accent");
    },
    check: async (p) => {
      if (!(await p.$(".filter.accent[aria-current]"))) return "the count chip is not on";
      const tags = await p.$$eval(".card", (cs) => cs.map((c) => !!c.querySelector(".tag.accent")));
      return tags.length && tags.every(Boolean) ? null : "lists a ticket that is not « Nouvelle »";
    },
  },
  // The venue selector: the second followed venue picked from it (after « Toutes »).
  {
    name: "affiche-venue",
    go: async (p) => {
      await p.click(`${venue} .picker`);
      return submit(p, `${venue} li:nth-child(3) a`);
    },
    check: async (p) => {
      const label = await p.textContent(`${venue} a[aria-current="true"]`);
      if (!(await p.textContent(`${venue} .picker`)).endsWith(label)) return "the button does not name the venue";
      return (await p.$(`${venue} .picker-clear`)) ? null : "no link clearing the venue";
    },
  },
  // The genre selector, opened (its list over the page, through the screen loop's axe, dark, 200 % checks), on
  // « À l'affiche »; then a family picked from it, there and on « Notre liste ».
  {
    name: "genre-open",
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      await p.click(`${genre} .picker`);
      return null;
    },
    check: async (p) => {
      if (!(await p.isVisible(`${genre} li a:text-is("Tous")`))) return "the open selector shows no « Tous »";
      if ((await p.$$(`${genre} a[aria-current]`)).length !== 1) return "not one current choice in the selector";
      await p.setViewportSize({ width: 320, height: 844 });
      const wide = await p.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
      await p.setViewportSize({ width: 390, height: 844 });
      if (wide) return "at 320 px the open selector scrolls horizontally";
      // Over the page: the buttons beside it stay put, and a tap above the list closes it without reaching the page.
      const tops = () => p.$$eval("button.picker", (bs) => bs.map((b) => b.getBoundingClientRect().top).join());
      const open = await tops();
      await p.keyboard.press("Escape");
      if ((await tops()) !== open) return "opening the selector moves the buttons";
      await p.click(`${genre} .picker`);
      const url = p.url();
      await p.mouse.click(195, 150);
      if (p.url() !== url || (await p.isVisible(`${genre} .picker-list`))) return "a tap beside the list did not just close it";
      // On a computer, a dropdown: the list right under its button, left edges aligned.
      await p.setViewportSize({ width: 1024, height: 844 });
      await p.click(`${genre} .picker`);
      const gap = await p.$eval(genre, (nav) => {
        const b = nav.querySelector("button.picker").getBoundingClientRect();
        const u = nav.querySelector("ul").getBoundingClientRect();
        return Math.abs(u.left - b.left) < 1 && u.top >= b.bottom && u.top - b.bottom < 16;
      });
      await p.keyboard.press("Escape");
      await p.setViewportSize({ width: 390, height: 844 });
      if (!gap) return "on a computer the list is not right under its button";
      await p.click(`${genre} .picker`);
      return null;
    },
  },
  ...[
    ["affiche-genre", `${groupURL}/listings`],
    ["list-genre", groupURL],
  ].map(([name, url]) => ({
    name,
    go: async (p) => {
      await p.goto(url);
      await p.click(`${genre} .picker`);
      return submit(p, `${genre} li:nth-child(2) a`);
    },
    check: async (p) => {
      if (!(await p.$(`${genre} li:nth-child(2) a[aria-current="true"]`))) return "no genre selected";
      const label = await p.textContent(`${genre} li:nth-child(2) a`);
      if (!(await p.textContent(`${genre} .picker`)).endsWith(label)) return "the button does not name the family";
      if (!(await p.$(`${genre} .picker-clear`))) return "no link clearing the genre";
      return (await p.$(".card")) ? null : "no ticket under the genre";
    },
  })),
  // A member's new kind of outing makes its own family: « Randonnée » picked on « Notre liste », its card in a kind tone.
  {
    name: "list-kind",
    go: async (p) => {
      await p.goto(groupURL);
      await p.click(`${genre} .picker`);
      return submit(p, `${genre} li a:text-is("Randonnée")`);
    },
    check: async (p) => {
      if (!(await p.textContent(`${genre} .picker`)).endsWith("Randonnée")) return "the button does not name « Randonnée »";
      if (!(await p.$(`${genre} a[aria-current="true"] .swatch[class*="fam-k"]`))) return "the chip has no kind tone";
      const stubs = await p.$$eval(".card .stub", (ss) => ss.map((s) => [...s.classList].some((c) => /^fam-k\d+$/.test(c))));
      return stubs.length === 1 && stubs[0] ? null : `want one card in a kind tone, got ${JSON.stringify(stubs)}`;
    },
  },
  {
    name: "import-concert",
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      return submit(p, ".card:has(.announced) .artist a");
    },
    check: async (p) =>
      (await p.textContent(".back")).includes("À l'affiche") ? null : "the back link does not lead to « À l'affiche »",
  },
  {
    // An import nobody answered, added by hand: pointed to it, no « Ajouter quand même ».
    name: "add-duplicate-import",
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      const artist = await p.textContent(".card:has(.announced) .artist a");
      const date = (await p.getAttribute(".card:has(.announced) time", "datetime")).slice(0, 10);
      await p.goto(`${groupURL}/concerts/new`);
      await p.fill("#artist", artist);
      await p.fill("#date", date);
      await p.fill("#venue", "Ailleurs");
      return Promise.all([p.waitForNavigation(), p.press("#venue", "Enter")]).then(([r]) => r);
    },
    check: async (p) => {
      if (!(await p.textContent("#duplicate")).includes("est à l'affiche")) return "not the « À l'affiche » warning";
      if (await p.$('button:has-text("Ajouter quand même")')) return "« Ajouter quand même » is offered";
      return (await p.evaluate(() => document.activeElement?.textContent)) === "Voir cette sortie"
        ? null
        : "focus is not on « Voir cette sortie »";
    },
  },
  {
    // Last of « À l'affiche »: the answer moves that import to the list.
    name: "affiche-answer",
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      const card = await p.getAttribute(".card:has(.announced)", "id");
      await p.focus(`#${card}-going`);
      await p.keyboard.press("Enter");
      await p.waitForSelector(`#${card}-going[aria-pressed="true"]`);
      return null;
    },
    check: async (p) => {
      const card = await p.getAttribute(".card:has(.announced)", "id");
      if (!(await focusOn(p, `${card}-going`))) return "focus left « J'y vais » after the swap";
      const artist = await p.textContent(`#${card} .artist a`);
      const said = await p.textContent("#answer-status[role=status]");
      if (!said.startsWith(`${artist} : J'y vais. Ajoutée à la liste du groupe.`)) return `status region says « ${said} »`;
      // Shown on the card too, for the eyes.
      return (await p.isVisible(`#${card} .note:text-is("Ajoutée à la liste du groupe.")`)) ? null : "no visible note on the card";
    },
  },
  // The head, in a genre family (concertHead), its date a band at 200 %; the facts: each label beside its value, above
  // it with text at 200 % (the screen loop checks the overflow).
  {
    name: "concert",
    go: (p) => p.goto(`${groupURL}/concerts/1`),
    check: async (p) => {
      const head = (await concertHead(p)) ?? (await bandAt200(p, ".head .date", ".head", ".head h1"));
      if (head) return head;
      // « Agenda »'s pills always sit under their label, the other values beside theirs at 100 %.
      const above = () =>
        p.$$eval(".facts-list dt:not(:has(+ dd.links))", (dts) =>
          dts.map((dt) => dt.getBoundingClientRect().bottom <= dt.nextElementSibling.getBoundingClientRect().top),
        );
      const agenda = await p.$eval(".facts-list dt:has(+ dd.links)", (dt) => ({
        above: dt.getBoundingClientRect().bottom <= dt.nextElementSibling.getBoundingClientRect().top,
        // One line: every rect of the pill's words shares one top.
        oneLine: [...dt.nextElementSibling.querySelectorAll(".pill")].every((a) => {
          const tops = [...a.childNodes]
            .filter((n) => n.nodeType === Node.TEXT_NODE && n.textContent.trim())
            .flatMap((n) => {
              const range = document.createRange();
              range.selectNodeContents(n);
              return [...range.getClientRects()].map((r) => Math.round(r.top));
            });
          return tops.length > 0 && new Set(tops).size === 1;
        }),
      }));
      if (!agenda.above) return "« Agenda »'s pills are beside their label";
      if (!agenda.oneLine) return "an « Agenda » pill wraps at 390 px";
      const at100 = await above();
      await p.evaluate(() => (document.documentElement.style.fontSize = "200%"));
      const at200 = await above();
      await p.evaluate(() => (document.documentElement.style.fontSize = ""));
      if (!at100.length) return "no facts list";
      if (at100.some(Boolean)) return "at 100 % a label sits above its value";
      if (!at200.every(Boolean)) return "at 200 % a label sits beside its value";
      // « Agenda »'s links, one per line, fit the ticket on a 320 px phone, at 200 % too.
      await p.setViewportSize({ width: 320, height: 844 });
      const fits = () =>
        p.$eval(".facts-list dd.links", (dd) => {
          const right = dd.closest(".ticket").getBoundingClientRect().right;
          return [...dd.children].every((a) => a.getBoundingClientRect().right <= right);
        });
      const fit100 = await fits();
      await p.evaluate(() => (document.documentElement.style.fontSize = "200%"));
      const fit200 = await fits();
      await p.evaluate(() => (document.documentElement.style.fontSize = ""));
      await p.setViewportSize({ width: 390, height: 844 });
      if (!(await p.$('.facts-list a:has-text("Toutes mes sorties dans mon agenda")'))) return "no link to « Mon agenda »";
      if (!(fit100 && fit200)) return `at 320 px the « Agenda » row overflows its ticket (100 %: ${fit100}, 200 %: ${fit200})`;
      // The page's answers while sending; aborted, so the concert keeps its answers for the next screens.
      return sending(p, {
        click: '.ticket .mine:not(.rating, .spare) button[aria-pressed="false"] >> nth=0',
        form: ".ticket .mine:not(.rating, .spare)",
        ring: ".ticket .mine:not(.rating, .spare) button",
        url: "**/concerts/*/status",
        still: true,
        release: (route) => route.abort(),
      });
    },
  },
  {
    // axe skips the content of a closed <details>.
    name: "about-open",
    go: async (p) => {
      await p.click(".about summary");
      return null;
    },
  },
  {
    // Yuksek (concert 2): Léa goes without spare places; Tom has 2 spare.
    name: "ticket-htmx",
    go: async (p) => {
      await p.goto(`${groupURL}/concerts/2`);
      await p.click("#c2-spare2");
      await p.waitForSelector('#c2-spare2[aria-pressed="true"]');
      return null;
    },
    check: async (p) => {
      if (!(await focusOn(p, "c2-spare2"))) return "focus left the pressed spare button";
      const lines = await p.$$eval(".who", (ws) => ws.map((w) => w.textContent));
      if (!lines.some((l) => l.includes("toi (2)"))) return "no « toi (2) » line";
      const framed = (await forcedFrames(p, ".ticket .mine:not(.rating, .spare) .answer")) ?? (await forcedFrames(p, ".ticket .spare .answer"));
      if (framed) return framed;
      // Yuksek has no genre: the « Autres » head.
      const head = await concertHead(p);
      if (head) return head;
      await p.setViewportSize({ width: 320, height: 844 });
      const wide = await p.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
      await p.setViewportSize({ width: 390, height: 844 });
      return wide ? "at 320 px the page scrolls horizontally" : null;
    },
  },
  // Concert 1 is edited twice by the demo (revisions 1 and 2).
  {
    name: "history",
    go: (p) => p.goto(`${groupURL}/concerts/1/history`),
    // Blocks with a struck old value and a bold new one; each revert described by its block's heading; the creation last.
    check: async (p) => {
      if (!(await p.$(".diff del")) || !(await p.$(".diff ins"))) return "no struck and new values";
      const described = await p.$$eval("button.link[aria-describedby]", (bs) =>
        bs.every((b) => document.getElementById(b.getAttribute("aria-describedby"))?.closest(".panel") === b.closest(".panel")),
      );
      if (!described) return "a revert is not described by its own block's heading";
      const last = await p.$eval("main .panel:last-of-type h2", (h) => h.textContent);
      return last.includes("a ajouté la sortie") ? null : `the last block is not the creation: ${last}`;
    },
  },
  { name: "saved", go: (p) => p.goto(`${groupURL}/concerts/1?saved=2`) },
  {
    name: "edit",
    go: (p) => p.goto(`${groupURL}/concerts/1/edit`),
    // « Relire la billetterie » while the page is read: « Lecture de la page… » appears, so the layout may move.
    check: (p) =>
      sending(p, {
        click: 'button:has-text("Relire la billetterie")',
        form: ".prefill",
        ring: ".prefill .wait span",
        url: "**/concerts/*/refresh",
        still: false,
        release: (route) => route.abort(),
      }),
  },
  {
    name: "refresh-failed",
    go: async (p) => {
      await p.fill("#ticket_url", "https://concert.invalid/billets");
      await p.click('button:has-text("Relire la billetterie")');
      await p.waitForSelector(".prefill-msg");
      return null;
    },
  },
  {
    // The demo's Lysistrata: Marc moved it, then its ticketing page (demoFetch) said sold out.
    name: "refresh-differs",
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      const id = (await p.getAttribute('.card:has-text("Lysistrata")', "id")).slice(1);
      await p.goto(`${groupURL}/concerts/${id}/edit`);
      await p.click('button:has-text("Relire la billetterie")');
      await p.waitForSelector("#refresh-summary");
      return null;
    },
    check: async (p) => {
      if (!(await focusOn(p, "time"))) return "focus is not on the first differing field";
      const summary = await p.textContent("#refresh-summary");
      return summary.startsWith("2 champs diffèrent") ? null : `summary says « ${summary} »`;
    },
  },
  {
    name: "refresh-use",
    go: async (p) => {
      await p.click('#sold_out-source button:has-text("Utiliser")');
      await p.waitForSelector("#sold_out:checked");
      return null;
    },
    check: async (p) => {
      if (!(await focusOn(p, "sold_out"))) return "focus is not on the replaced field";
      return (await p.$("#time-source")) ? null : "the other difference is no longer offered";
    },
  },
  {
    // The demo's import without a genre: its page offers to add one.
    name: "genre-new",
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      const id = (await p.getAttribute('.card:has-text("Maîtrise de Grenoble")', "id")).slice(1);
      return p.goto(`${groupURL}/concerts/${id}`);
    },
    check: async (p) => ((await p.isVisible("#genre-new #genre")) ? null : "no « Genre » field"),
  },
  {
    name: "genre-added",
    go: async (p) => {
      await p.fill("#genre", "Classique");
      return submit(p, "#genre-new button");
    },
    check: async (p) => {
      const said = await p.textContent(".banner p");
      if (!said.startsWith("Genre ajouté, rangé dans")) return `banner says « ${said} »`;
      return (await p.$("#genre-new")) ? "the form is still there" : null;
    },
  },
  {
    // The blank add form folds its optional fields but « Heure » and the ticket link; « Enregistrer » is its only filled button.
    name: "add",
    go: (p) => p.goto(`${groupURL}/concerts/new`),
    check: async (p) => {
      if (await p.$eval(".more-fields", (d) => d.open)) return "« Plus de détails » is open";
      if (await p.$(".more-fields #time, .more-fields #ticket_url")) return "« Heure » or the ticket link is folded";
      if (!(await p.$(".more-fields #address"))) return "the empty address is not folded";
      const filled = await p.$$eval("main .button:not(.secondary)", (bs) => bs.map((b) => b.textContent.trim()));
      return filled.join() === "Enregistrer" ? null : `filled buttons: ${filled.join(", ")}`;
    },
  },
  {
    // « Liens d'écoute » follow the line-up as « Artiste » changes, links kept by artist.
    name: "listen-swap",
    go: async (p) => {
      await p.fill("#artist", "Bagarre + Pomme");
      await p.press("#artist", "Tab");
      await p.waitForSelector("#listen-2");
      await p.fill("#listen-1", "https://soundcloud.com/bagarre");
      await p.fill("#artist", "Pomme + Bagarre");
      await p.press("#artist", "Tab");
      await p.waitForSelector('label[for="listen-1"]:has-text("Pomme")');
      return null;
    },
    check: async (p) => {
      const kept = await p.inputValue("#listen-2");
      return kept === "https://soundcloud.com/bagarre" ? null : `Bagarre's link is « ${kept} » after the swap`;
    },
  },
  {
    name: "prefill-failed",
    go: async (p) => {
      await p.fill("#url", "https://concert.invalid/billets");
      await p.click('button:has-text("Pré-remplir")');
      await p.waitForSelector(".prefill-msg");
      return null;
    },
    check: async (p) => ((await p.$(".more-fields")) ? "a field is folded after a failed read" : null),
  },
  {
    // The demo's Bagarre (demoFetch): the optional fields left empty fold under « Plus de détails », closed.
    name: "prefilled",
    go: async (p) => {
      await p.fill("#url", "https://example.com/belle-electrique/bagarre");
      await p.click('button:has-text("Pré-remplir")');
      await p.waitForSelector(".more-fields");
      return null;
    },
    check: async (p) => {
      if (await p.$eval(".more-fields", (d) => d.open)) return "« Plus de détails » is open";
      if (await p.$(".more-fields #artist, .more-fields #ticket_url")) return "a prefilled field is folded";
      return (await p.$(".more-fields #description")) ? null : "the empty description is not folded";
    },
  },
  {
    name: "add-errors",
    go: async (p) => {
      await p.fill("#ticket_url", "ftp://nope");
      // Skip the browser's own checks to reach the server's error page.
      await p.$eval("form.stack", (f) => (f.noValidate = true));
      return submit(p, 'button:has-text("Enregistrer")');
    },
  },
  {
    name: "added",
    go: async (p) => {
      await p.fill("#artist", "Nouveau groupe");
      await p.fill("#date", "2031-05-17");
      await p.fill("#venue", "Le Trabendo");
      await p.fill("#ticket_url", "");
      return submit(p, 'button:has-text("Enregistrer")');
    },
  },
  {
    // The concert added above, again, submitted with Enter: warned, not added.
    name: "add-duplicate",
    go: async (p) => {
      await p.goto(`${groupURL}/concerts/new`);
      await p.fill("#artist", "nouveau groupe");
      await p.fill("#date", "2031-05-17");
      await p.fill("#venue", "Le Trabendo");
      return Promise.all([p.waitForNavigation(), p.press("#venue", "Enter")]).then(([r]) => r);
    },
    check: async (p) =>
      (await p.evaluate(() => document.activeElement?.textContent)) === "Voir cette sortie"
        ? null
        : "focus is not on « Voir cette sortie »",
  },
  {
    name: "deleted",
    go: async (p) => {
      await p.goto(`${groupURL}/concerts/1`);
      return submit(p, 'button:has-text("Supprimer la sortie")');
    },
  },
  // The concert deleted above, as reached from a shared link: 404 page.
  { name: "not-found", go: (p) => p.goto(`${groupURL}/concerts/1`) },
  // Outside any group: the same page for an unknown path, secret or the site's root without group cookies.
  { name: "not-found-page", go: (p) => p.goto(new URL("/pas-une-page", groupURL).href) },
  // The site's root, with the two groups the picker screen opened.
  { name: "start", go: (p) => p.goto(new URL("/", groupURL).href) },
  // The 500 page, served by the demo at /catalog/error: returned as an in-page screen, since the loop stops on a 5xx.
  {
    name: "error",
    go: async (p) => {
      errorStatus = (await p.goto(new URL("/catalog/error", groupURL).href)).status();
      return null;
    },
    check: async (p) => {
      if (errorStatus !== 500) return `HTTP ${errorStatus}, want 500`;
      if (!(await p.$('h1:text-is("Ça n\'a pas marché")'))) return "no « Ça n'a pas marché »";
      return (await p.$('a.button:text-is("Réessayer")')) ? null : "no « Réessayer »";
    },
  },
  // The demo's catalogue: every named value and component in each state (axe, vnu and the widths come from the loop).
  {
    name: "catalogue",
    go: async (p) => {
      const resp = await p.goto(new URL("/catalog", groupURL).href);
      catalogueStatus = resp.status();
      return resp;
    },
    check: async (p) => {
      if (catalogueStatus !== 200) return `HTTP ${catalogueStatus}`;
      const problems = [];
      await p.setViewportSize({ width: 320, height: 844 });
      if (await p.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth))
        problems.push("at 320 px the page scrolls horizontally");
      await p.setViewportSize({ width: 390, height: 844 });
      // « Quoi de neuf »'s dot keeps its border where forced colors drop its fill.
      await p.emulateMedia({ forcedColors: "active" });
      const dotKept = await p.$eval(".new-dot", (d) => {
        const s = getComputedStyle(d);
        const bg = getComputedStyle(d.closest(".panel")).backgroundColor;
        return s.borderTopStyle === "solid" && parseFloat(s.borderTopWidth) > 0 && s.borderTopColor !== bg && s.backgroundColor === bg;
      });
      await p.emulateMedia({ forcedColors: "none" });
      if (!dotKept) problems.push("in forced colors the new-dot has no border");
      const stubs = await p.$$eval(".stub", (ss) =>
        ss.map((s) => ({ narrow: !!s.closest(".cat-narrow"), band: s.offsetWidth > s.offsetHeight })),
      );
      if (!stubs.some((s) => s.narrow)) problems.push("no card in the narrow box");
      if (stubs.some((s) => s.narrow !== s.band)) problems.push("a stub is a band outside the narrow box, or not one inside");
      // Every tile, upcoming and past, « Autres » included: one in its card's fill, fill and border, would vanish (U5).
      // With no border, the border colour computes to the text colour: only a solid, non-zero border counts.
      for (const colorScheme of ["light", "dark"]) {
        await p.emulateMedia({ colorScheme });
        const lost = await p.$$eval(".card .stub", (ss) =>
          ss.filter((s) => {
            const [card, tile] = [getComputedStyle(s.closest(".card")), getComputedStyle(s)];
            const border = ["Top", "Right", "Bottom", "Left"].some(
              (e) => tile[`border${e}Style`] === "solid" && parseFloat(tile[`border${e}Width`]) > 0 && tile[`border${e}Color`] !== card.backgroundColor,
            );
            return tile.backgroundColor === card.backgroundColor && !border;
          }).map((s) => s.closest(".card").querySelector(".artist").textContent.trim()),
        );
        if (!lost.length) continue;
        problems.push(`a tile has its card's fill and border (${colorScheme}): ${lost.join(" | ")}`);
      }
      const labels = await p.$$eval(".facts-list dt:not(:has(+ dd.links))", (dts) =>
        dts.map((dt) => ({
          narrow: !!dt.closest(".cat-narrow"),
          above: dt.getBoundingClientRect().bottom <= dt.nextElementSibling.getBoundingClientRect().top,
        })),
      );
      if (!labels.some((l) => l.narrow)) problems.push("no facts list in the narrow box");
      if (labels.some((l) => l.narrow !== l.above)) problems.push("a fact's label is above its value outside the narrow box, or beside it inside");
      // Touch targets (the context has touch); the footer links, « Billets », « Même jour »'s and the card-wide artist link are 24 px
      // targets by design.
      const small = await p.$$eval("button, a, summary", (els) =>
        els
          .filter((e) => e.getClientRects().length && !e.closest(".visually-hidden, .foot") && !e.matches(".tickets, .artist a, .same-day a"))
          .filter((e) => e.getBoundingClientRect().height < 44)
          .map((e) => e.textContent.trim().slice(0, 30)),
      );
      if (small.length) problems.push(`under 44 px tall: ${small.join(" | ")}`);
      await p.emulateMedia({ forcedColors: "active" });
      await p.screenshot({ path: `${shotsDir}/catalogue-forced.png`, fullPage: true, animations: "disabled" });
      await p.emulateMedia({ forcedColors: "none" });
      return problems.join("; ") || null;
    },
  },
  // A sold-out concert with a ticket link: « Billetterie » secondary, under the line saying why it stays.
  {
    name: "concert-soldout",
    go: async (p) => {
      await p.goto(groupURL);
      return submit(p, '.artist a:text-is("Pomme")');
    },
    check: async (p) => {
      if (!(await p.$('.side a.button.secondary:text-is("Billetterie")'))) return "« Billetterie » is not secondary";
      return (await p.isVisible('.side .hint:has-text("des places reviennent parfois")')) ? null : "no sold-out line";
    },
  },
  // What a venue says of a concert it announced (demoImports): tag and hint; cancelled, no « Billetterie ».
  ...[
    ["cancelled", "Cabaret mécanique", "Annulé", null],
    ["postponed", "Orchestre National de Barbès + Les Ogres de Barback & invités", "Reporté", "vérifie la date"],
    ["gone", "Ensemble baroque alpin", "Plus annoncé par la salle", "ne l'annonce plus"],
  ].map(([name, artist, tag, hint]) => ({
    name: `concert-${name}`,
    go: async (p) => {
      await p.goto(`${groupURL}/listings`);
      return submit(p, `.artist a:text-is("${artist}")`);
    },
    check: async (p) => {
      if (!(await p.isVisible(`.ticket .tag:text-is("${tag}")`))) return `no « ${tag} »`;
      if (hint && !(await p.isVisible(`.ticket .hint:has-text("${hint}")`))) return "no hint";
      return !!(await p.$('.side a:text-is("Billetterie")')) === !!hint ? null : "« Billetterie » only unless cancelled";
    },
  })),
  // A film without a link: its pill offers the trailer, its date column takes the cinema fill.
  {
    name: "concert-film",
    go: async (p) => {
      await p.goto(groupURL);
      return submit(p, `.artist a:text-is("Anatomie d'une chute")`);
    },
    check: async (p) => {
      const pills = await p.$$eval(".listen .pill", (as) => as.map((a) => a.textContent.trim()));
      if (pills.length !== 1 || !pills[0].startsWith("Bande-annonce")) return `want one « Bande-annonce » pill, got ${JSON.stringify(pills)}`;
      return (await p.$(".head.fam-cinema .date")) ? null : "the date column has no cinema fill";
    },
  },
  // « Réglages », from the header's gear.
  {
    name: "settings",
    go: async (p) => {
      await p.goto(groupURL);
      return submit(p, "a.gear");
    },
    check: async (p) => {
      if (!(await p.$('h1:text-is("Réglages")'))) return "the gear does not lead to « Réglages »";
      return (await p.$('a.button[href="/status"]:text-is("État du service")')) ? null : "no « État du service » for the operator";
    },
  },
  // The sign-out's confirmation on Léa's only device (every context so far shares its cookie): the warning.
  {
    name: "device-sign-out",
    go: (p) => submit(p, 'a:has-text("Se déconnecter de cet appareil")'),
    check: async (p) => ((await p.isVisible('p:has-text("C\'est ton seul appareil")')) ? null : "no last-device warning"),
  },
  // « Comment ça marche », from « Réglages »' « Aide »: the screens then one panel per feature, the browser-tab line shown here.
  {
    name: "help",
    go: async (p) => {
      await p.goto(`${groupURL}/settings`);
      return submit(p, 'main a.button:has-text("Comment ça marche")');
    },
    check: async (p) => {
      if (!(await p.$('h1:text-is("Comment ça marche")'))) return "« Aide » does not lead to « Comment ça marche »";
      if ((await p.$$("main section.panel")).length !== 12) return "want 12 sections";
      return (await p.isVisible(".in-browser")) ? null : "« Tu lis ceci dans le navigateur » hidden in a browser tab";
    },
  },
  // « Une idée, un bug ? », empty: the hint follows the choice, and the field is described by the one shown.
  {
    name: "feedback",
    go: (p) => p.goto(`${groupURL}/feedback?from=concert&concert=2`),
    check: async (p) => {
      const hints = () => p.$$eval("#body-hint p", (ps) => ps.filter((e) => e.checkVisibility()).map((e) => e.className).join());
      if ((await hints()) !== "for-bug") return `a problem's hint: ${await hints()}`;
      await p.check('input[value="idea"]');
      if ((await hints()) !== "for-idea") return `an idea's hint: ${await hints()}`;
      if (await p.$("h2")) return "messages before any was sent";
      await p.click("details summary");
      const shown = await p.textContent("#display-shown");
      if (!(await p.isVisible("#display-shown")) || shown !== "navigateur, 390 × 844" || (await p.inputValue("#display")) !== shown) return `display attached: « ${shown} »`;
      return (await p.isVisible('dd:text-is("Page d\'une sortie")')) ? null : "the page one came from is not shown";
    },
  },
  // Sent: the thanks, then the message with its state, a long link not widening the page.
  {
    name: "feedback-sent",
    go: async (p) => {
      await p.fill("#body", `Un filtre par ville.\n\nComme sur https://example.com/${"filtre-par-ville-".repeat(6)}`);
      return submit(p, 'button:text-is("Envoyer")');
    },
    check: async (p) => {
      if (!(await p.isVisible('.banner:has-text("Merci")'))) return "no thanks once sent";
      return (await p.isVisible('.panel:has(h3:text-is("Une idée")):has-text("Reçu")')) ? null : "the message sent is not listed";
    },
  },
  // The operator's status page, from « Réglages »: the failing venue first, the rest on one line. Another
  // browser gets the unknown path's page.
  {
    name: "status",
    go: async (p) => {
      await p.goto(`${groupURL}/settings`);
      return submit(p, 'a:has-text("État du service")');
    },
    check: async (p) => {
      if (!(await p.$('.panel h3:has-text("Le programme de La Source a changé de forme")'))) return "no failing La Source";
      if (!(await p.$('p:has-text("1 salle, synchro, sauvegarde")'))) return "no line of the sources ok";
      const stranger = await browser.newContext();
      try {
        const sp = await stranger.newPage();
        const r = await sp.goto(p.url());
        if (r.status() !== 404 || !(await sp.$('h1:text-is("Page introuvable")'))) return `another browser gets HTTP ${r.status()}`;
      } finally {
        await stranger.close();
      }
      return null;
    },
  },
  // The message « feedback-sent » left, asked about: it stays, marked « Répondu », and its author reads the question.
  {
    name: "status-answered",
    go: async (p) => {
      await p.fill('.panel:has-text("Un filtre par ville.") textarea', "Une ville à la fois\u202f?");
      return submit(p, '.panel:has-text("Un filtre par ville.") button:has-text("Répondre")');
    },
    check: async (p) => {
      if (!(await p.isVisible('#messages ~ .panel:has-text("Un filtre par ville."):has-text("Répondu")'))) return "the message is not marked « Répondu »";
      const author = await p.context().newPage();
      try {
        // The banner leads to the answer, and is gone once back, though the browser kept the page.
        await author.goto(groupURL);
        if (!(await author.isVisible('.banner:has-text("Réponse à ton message\u202f: Reçu.")'))) return "no banner for the answer";
        await submit(author, '.banner a:has-text("Voir")');
        if (!(await author.isVisible('.reply:has-text("Une ville à la fois")'))) return "the author does not see the answer";
        await author.click('a.back:has-text("Retour")');
        await author.waitForURL(groupURL);
        await author.waitForSelector('.banner:has-text("Réponse à ton message")', { state: "detached" });
        return null;
      } finally {
        await author.close();
      }
    },
  },
  // The test alert asked: the page says it waits for notify, without the button. Another browser's POST gets
  // what any unknown path's POST gets.
  {
    name: "status-test",
    go: (p) => submit(p, 'button:has-text("M\'envoyer une alerte d\'essai")'),
    check: async (p) => {
      if (new URL(p.url()).pathname !== "/status") return `the ask lands on ${p.url()}`;
      if (!(await p.isVisible('p:has-text("Essai demandé le")'))) return "no pending test line";
      if (await p.$('button:has-text("alerte d\'essai")')) return "the button stays once asked";
      const stranger = await browser.newContext();
      try {
        const [test, unknown] = [await stranger.request.post(p.url() + "/test"), await stranger.request.post(new URL("/nope", p.url()).href)];
        if (test.status() !== unknown.status() || test.headers().allow !== unknown.headers().allow) {
          return `another browser's ask gets HTTP ${test.status()} (Allow ${test.headers().allow}), an unknown POST ${unknown.status()}`;
        }
      } finally {
        await stranger.close();
      }
      return null;
    },
  },
  // « Ajouter un appareil »: the code, its expiry and where to type it, never cached.
  {
    name: "device-code",
    go: async (p) => {
      await p.goto(`${groupURL}/settings`);
      const r = await submit(p, 'button:has-text("Ajouter un appareil")');
      codeCache = r.headers()["cache-control"];
      return r;
    },
    check: async (p) => {
      if (codeCache !== "no-store") return `the code page is sent with Cache-Control: ${codeCache}`;
      deviceCode = (await p.textContent(".code")).trim();
      if (!/^\d{3}\u202f\d{3}$/.test(deviceCode)) return `the code reads « ${deviceCode} »`;
      if (!(await p.isVisible('p:has-text("Valable jusqu")'))) return "no expiry";
      return (await p.isVisible('p:has-text("aussi sur ce téléphone")')) ? null : "no word of this phone's home-screen app";
    },
  },
  // Another browser (cookies cleared; « public » puts Léa's back) types a wrong code: the error, tied to the field.
  {
    name: "join-code-error",
    go: async (p) => {
      await p.context().clearCookies();
      await p.goto(groupURL);
      await p.fill("#code", deviceCode.replace(/\d$/, (d) => (Number(d) + 1) % 10));
      return submit(p, 'button:has-text("Valider le code")');
    },
    check: async (p) => {
      if (!(await p.isVisible("#code-error"))) return "no error under the code field";
      return (await p.getAttribute("#code", "aria-describedby"))?.includes("code-error") ? null : "the error is not tied to the code field";
    },
  },
  // The right code, its space typed too: this browser is Léa's second device.
  {
    name: "join-code",
    go: async (p) => {
      await p.fill("#code", deviceCode);
      return submit(p, 'button:has-text("Valider le code")');
    },
    check: async (p) => {
      if (await p.$('.banner:has-text("réservé à cet appareil")')) return "the account banner after a code sign-in";
      await p.goto(`${groupURL}/settings`);
      return (await p.textContent("main")).includes("tu es Léa") ? null : "not signed in as Léa after the code";
    },
  },
  // Signing this second device out: the invitation again, the browser's push subscription dropped by push.js, and
  // Léa's first device still signed in.
  {
    name: "signed-out",
    go: async (p) => {
      await p.goto(`${groupURL}/settings`);
      await p.waitForSelector("[data-push-on]:visible, [data-push-off]:visible");
      if (await p.isVisible("[data-push-on]")) {
        await p.click("[data-push-on]");
        await p.waitForSelector('#push [role=status]:has-text("Activées pour")');
      }
      if (!(await p.evaluate(() => localStorage.getItem("pushSub")))) throw new Error("signed-out: no subscription to drop");
      await p.goto(`${groupURL}/device/sign-out`);
      if (await p.isVisible('p:has-text("seul appareil")')) throw new Error("signed-out: last-device warning with two devices");
      return submit(p, 'button:has-text("Me déconnecter")');
    },
    check: async (p) => {
      if (!(await p.$('h1:has-text("Rejoindre")'))) return "not the invitation after signing out";
      if (await p.evaluate(() => localStorage.getItem("pushSub"))) return "the browser kept its push subscription";
      const first = await browser.newContext({ storageState: { cookies: leaCookies, origins: [] } });
      const fp = await first.newPage();
      await fp.goto(groupURL);
      const still = await fp.$("a.gear");
      await first.close();
      return still ? null : "Léa's first device was signed out too";
    },
  },
  // 20 wrong codes close code entry for that group, the second one: no later screen types a code there.
  {
    name: "join-code-locked",
    go: async (p) => {
      await p.context().clearCookies();
      await p.goto(otherURL);
      const statuses = await p.evaluate(async (path) => {
        const s = [];
        for (let i = 0; i < 20; i++) s.push((await fetch(path, { method: "POST", body: new URLSearchParams({ code: "000000" }) })).status);
        return s;
      }, `${new URL(otherURL).pathname}/join/code`);
      if (statuses.some((s) => s !== 422)) throw new Error(`join-code-locked: wrong codes answered ${statuses}`);
      await p.fill("#code", "000000");
      return submit(p, 'button:has-text("Valider le code")');
    },
    check: async (p) => ((await p.textContent("#code-error")).includes("Trop d'essais") ? null : "no « Trop d'essais »"),
  },
  // The second group's invitation once Léa, its only member, claimed her name: no list, no « Pas dans la liste ? ».
  {
    name: "invitation-no-names",
    go: async (p) => {
      await p.context().clearCookies();
      return p.goto(otherURL);
    },
    check: async (p) => ((await p.$(".names, h2:has-text(\"Pas dans la liste\")")) ? "a names list where none is free" : null),
  },
  // A browser from before accounts whose old cookie names Marc (demo group 1, member 2), claimed: no account, the code
  // section first (no names list: Léa took the last free one).
  {
    name: "invitation-code-first",
    go: async (p) => {
      await p.context().clearCookies();
      const secret = new URL(groupURL).pathname.split("/")[2];
      await p.context().addCookies([{ name: "g1", value: `${secret}.2`, url: groupURL }]);
      return p.goto(groupURL);
    },
    check: async (p) => {
      if (!(await p.isVisible('p:has-text("depuis la mise à jour")'))) return "no word of the update";
      const [code, name] = await Promise.all(["#code", "#name"].map((s) => p.$eval(s, (e) => e.getBoundingClientRect().top)));
      return code < name ? null : "the code section is not first";
    },
  },
  // A live concert's public link opened by an outsider (last: it drops the cookies).
  {
    name: "public",
    go: async (p) => {
      await p.context().addCookies(leaCookies);
      await p.goto(groupURL);
      const href = await p.getAttribute(".card h3 a", "href");
      await p.context().clearCookies();
      return p.goto(new URL(href, groupURL).href);
    },
    check: async (p) => {
      const html = await p.content();
      if (!html.includes("Tu fais partie du groupe")) return "not the public card";
      return html.includes("/g/") ? "the public card links to the group" : null;
    },
  },
];

mkdirSync(htmlDir, { recursive: true });
mkdirSync(shotsDir, { recursive: true });
// Full Chromium's headless mode: the headless shell denies notifications, which the push steps need.
const browser = await chromium.launch({ channel: "chromium" });
const context = await browser.newContext({ viewport: { width: 390, height: 844 }, bypassCSP: true, hasTouch: true });
await context.grantPermissions(["notifications"], { origin: new URL(groupURL).origin });
// Push services are out of reach here: subscribe() gives an fcm.googleapis.com endpoint with valid keys,
// kept across pages; localStorage.pushStub fakes a blocked permission or iPhone Safari.
await context.addInitScript(function stubPush() {
  if (!window.PushManager) return;
  const mode = localStorage.getItem("pushStub");
  if (mode === "ios") Object.defineProperty(navigator, "standalone", { value: false });
  if (mode === "denied") Object.defineProperty(Notification, "permission", { get: () => "denied" });
  const asSub = (json) =>
    json && { endpoint: json.endpoint, toJSON: () => json, unsubscribe: async () => (localStorage.removeItem("pushSub"), true) };
  PushManager.prototype.getSubscription = async () => asSub(JSON.parse(localStorage.getItem("pushSub")));
  PushManager.prototype.subscribe = async () => {
    const b64 = (a) => btoa(String.fromCharCode(...a)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    const k = await crypto.subtle.generateKey({ name: "ECDH", namedCurve: "P-256" }, true, ["deriveBits"]);
    const p256dh = new Uint8Array(await crypto.subtle.exportKey("raw", k.publicKey));
    const json = {
      endpoint: "https://fcm.googleapis.com/fcm/send/verify-ui",
      keys: { p256dh: b64(p256dh), auth: b64(crypto.getRandomValues(new Uint8Array(16))) },
    };
    localStorage.setItem("pushSub", JSON.stringify(json));
    return asSub(json);
  };
});
const page = await context.newPage();
let failures = 0;
// A script error on any screen (push.js once took the help page's #push for its box).
let pageErrors = [];
page.on("pageerror", (e) => pageErrors.push(e.message));

// ONLY="help group": the steps and checks of every screen (each needs the state the ones before left), but axe and
// the screenshots for these screens alone.
const only = (process.env.ONLY ?? "").split(/[\s,]+/).filter(Boolean);
const unknown = only.filter((n) => !screens.some((s) => s.name === n));
if (unknown.length) throw new Error(`ONLY: no screen named ${unknown.join(", ")}`);

for (const s of screens) {
  pageErrors = [];
  const resp = await s.go(page);
  if (resp && resp.status() >= 500) throw new Error(`${s.name}: HTTP ${resp.status()}`);
  writeFileSync(`${htmlDir}/${s.name}.html`, resp ? await resp.text() : await page.content());
  const problem = await s.check?.(page);
  for (const e of pageErrors) {
    failures++;
    console.log(`check ${s.name}: script error: ${e}`);
  }
  if (problem) {
    failures++;
    console.log(`check ${s.name}: ${problem}`);
  }
  if (only.length && !only.includes(s.name)) continue;
  for (const width of [390, 768]) {
    // Whole page in view: a fixed bar then covers only the bottom padding, unless content
    // really sits under it (axe would otherwise report the bar's colors as a contrast issue).
    await page.setViewportSize({ width, height: 844 });
    const height = await page.evaluate(() => document.documentElement.scrollHeight);
    await page.setViewportSize({ width, height: Math.max(844, height) });
    if (await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)) {
      failures++;
      console.log(`check ${s.name} (${width} px): the page scrolls horizontally`);
    }
    for (const colorScheme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme });
      await page.evaluate(axeSource);
      const { violations } = await page.evaluate(() =>
        window.axe.run(document, { resultTypes: ["violations"] }),
      );
      for (const v of violations) {
        failures++;
        console.log(`axe ${s.name} (${width} px, ${colorScheme}): ${v.id}: ${v.help}`);
        for (const n of v.nodes) console.log(`  ${n.target.join(" ")}: ${n.failureSummary.split("\n").join(" ")}`);
      }
      // The viewport already spans the whole page, so this is a full-page shot.
      await page.screenshot({ path: `${shotsDir}/${s.name}-${width}-${colorScheme}.png`, animations: "disabled" });
    }
  }
  await page.setViewportSize({ width: 390, height: 844 });
  // Text at 200 % (the phone's font size setting) must not widen the page either.
  const wideAt200 = await page.evaluate(() => {
    const de = document.documentElement;
    de.style.fontSize = "200%";
    const wide = de.scrollWidth > de.clientWidth;
    de.style.fontSize = "";
    return wide;
  });
  if (wideAt200) {
    failures++;
    console.log(`check ${s.name} (390 px, text at 200 %): the page scrolls horizontally`);
  }
  console.log(`axe ${s.name}: checked 390 and 768 px, light and dark`);
}

// Colours axe cannot reach (an aria-hidden stub's fill, a ring, a border), from the served custom properties, light
// and dark: each family's date on its fill, each member tone against its disc text and as a ring lettered on paper,
// the pressed answer's text on its grey fill and its frame on the strip (paper), and text on the hover and press
// fills (outlined components, segments on their track).
{
  const p = await context.newPage();
  await p.goto(groupURL);
  const { families, tones } = await cssNames(p);
  for (const colorScheme of ["light", "dark"]) {
    await p.emulateMedia({ colorScheme });
    const v = await p.evaluate((names) => {
      const cs = getComputedStyle(document.documentElement);
      return Object.fromEntries(names.map((n) => [n, cs.getPropertyValue(`--${n}`).trim()]));
    }, [
      "fam-fg", "ink", "paper", "bg", "on-tone", "accent", "strip", "header-bg", "pressed-bg", "pressed-fg", "error", "hover", "press", "accent-hover", "danger-hover", "muted", "on-accent",
      ...families.map((f) => `fam-${f}-bg`),
      ...tones,
    ]);
    // Linear sRGB channels of a #rgb or #rrggbb value.
    const linear = (hex) => {
      const m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(hex);
      if (!m) throw new Error(`colour check: « ${hex} » is not a hex colour`);
      const h = m[1].length === 3 ? [...m[1]].map((c) => c + c).join("") : m[1];
      return [0, 2, 4].map((i) => {
        const c = parseInt(h.slice(i, i + 2), 16) / 255;
        return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
      });
    };
    const lum = (hex) => {
      const [r, g, b] = linear(hex);
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const ratio = (a, b) => {
      const [x, y] = [lum(v[a]), lum(v[b])].sort((p, q) => q - p);
      return (x + 0.05) / (y + 0.05);
    };
    // Upcoming cards' fills, as the browser computes them (paper, whatever the family), read back as hex through a
    // canvas: one probe card per family, and one without, so a fill given back to a family is checked.
    Object.assign(v, await p.evaluate((families) => {
      const ctx = Object.assign(document.createElement("canvas"), { width: 1, height: 1 }).getContext("2d", { willReadFrequently: true });
      const list = document.body.appendChild(document.createElement("ol"));
      list.className = "concerts";
      const fills = {};
      for (const f of [null, ...families]) {
        list.innerHTML = `<li><article class="card"><div class="stub${f ? ` fam-${f}` : ""}"></div></article></li>`;
        ctx.clearRect(0, 0, 1, 1);
        ctx.fillStyle = getComputedStyle(list.querySelector(".card")).backgroundColor;
        ctx.fillRect(0, 0, 1, 1);
        fills[f ? `card-${f}` : "card"] = "#" + [...ctx.getImageData(0, 0, 1, 1).data.slice(0, 3)].map((c) => c.toString(16).padStart(2, "0")).join("");
      }
      list.remove();
      return fills;
    }, families));
    const pairs = [
      ...families.map((f) => [`fam-${f}-bg`, "fam-fg", 4.5]),
      // Text on an upcoming card: its title, details and « Nouvelle » tag; « card » is the one without a family.
      ...["card", ...families.map((f) => `card-${f}`)].flatMap((c) => [["ink", c, 4.5], ["muted", c, 4.5], ["accent", c, 4.5]]),
      ...tones.flatMap((t) => [[t, "on-tone", 4.5], [t, "paper", 4.5]]),
      ["pressed-bg", "pressed-fg", 4.5],
      ["accent", "strip", 3],
      // As link text and as the focus ring, which axe ignores.
      ["accent", "paper", 4.5],
      ["accent", "bg", 4.5],
      // The destructive button's label and border.
      ["error", "paper", 4.5],
      ["error", "bg", 4.5],
      // Hover and press fills: a filled button's label, an outlined one's text and muted icons, a resting filter's
      // accent, the destructive label.
      ["accent-hover", "on-accent", 4.5],
      ...["hover", "press"].flatMap((f) => [["ink", f, 4.5], ["muted", f, 4.5], ["accent", f, 4.5]]),
      ["error", "danger-hover", 4.5],
      // The header's band: the group's name (accent text, also the switcher's icon and the focus ring), the bell and
      // name switcher, the other groups.
      ["accent", "header-bg", 4.5], ["ink", "header-bg", 4.5], ["muted", "header-bg", 4.5],
    ];
    // A chosen answer's fill sits beyond hover and press (darker in light, lighter in dark): a hovered segment never
    // looks chosen.
    const steps = ["hover", "press", "pressed-bg"].map((n) => lum(v[n]));
    if (!(colorScheme === "light" ? steps[0] > steps[1] && steps[1] > steps[2] : steps[0] < steps[1] && steps[1] < steps[2])) {
      failures++;
      console.log(`colour check (${colorScheme}): --pressed-bg ${v["pressed-bg"]} is not beyond --hover ${v.hover} and --press ${v.press}`);
    }
    let low = 0;
    for (const [a, b, min] of pairs) {
      const r = ratio(a, b);
      if (r < min) {
        low++;
        console.log(`colour check (${colorScheme}): --${a} ${v[a]} on --${b} ${v[b]} is ${r.toFixed(2)}:1, want ${min}:1`);
      }
    }
    failures += low;
    console.log(`colour check (${colorScheme}): ${pairs.length - low} of ${pairs.length} pairs pass`);
    // A stub's fill is its genre's only cue: no two fills closer in OKLab than the palette's closest pairs when this
    // check was added (rap / k0 light, pop / jazz dark).
    const oklab = (hex) => {
      const [r, g, b] = linear(hex);
      const [l, m, s] = [
        0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b,
        0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b,
        0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b,
      ].map(Math.cbrt);
      return [
        0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
        1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
        0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
      ];
    };
    const floor = colorScheme === "light" ? 0.045 : 0.035;
    let close = 0;
    const names = families.map((f) => `fam-${f}-bg`);
    names.forEach((a, i) =>
      names.slice(i + 1).forEach((b) => {
        const d = Math.hypot(...oklab(v[a]).map((x, k) => x - oklab(v[b])[k]));
        if (d < floor) {
          close++;
          console.log(`colour check (${colorScheme}): --${a} and --${b} are ${d.toFixed(3)} apart in OKLab, want ${floor}`);
        }
      }),
    );
    failures += close;
    console.log(`colour check (${colorScheme}): fills ${close ? close + " pairs too close" : "distinct"}`);
  }
  await p.emulateMedia({ colorScheme: "light" });
  await p.close();
}

// Hover, which axe never sees: with a mouse (no touch, so (hover: hover)), the catalogue's « Billetterie », « Modifier »,
// « Supprimer la sortie », an unpressed answer, a view tab and a pill each change fill when hovered and pass axe so, light and dark. With touch, a tapped button keeps its
// resting fill: no hover left behind.
{
  const mouse = await browser.newContext({ viewport: { width: 390, height: 844 } });
  const p = await mouse.newPage();
  await p.goto(new URL("/catalog", groupURL).href);
  if (!(await p.evaluate(() => matchMedia("(hover: hover)").matches))) {
    failures++;
    console.log("hover check: (hover: hover) is false without touch");
  }
  await p.evaluate(axeSource);
  let hovered = 0;
  const targets = [
    'a.button:not(.secondary):has-text("Billetterie") >> nth=0',
    'button.secondary:has-text("Modifier") >> nth=0',
    "button.danger",
    '.card .answer button[aria-pressed="false"] >> nth=0',
    '.tabbar a:not([aria-current]) >> nth=0',
    ".pill >> nth=0",
  ];
  for (const colorScheme of ["light", "dark"]) {
    await p.emulateMedia({ colorScheme });
    for (const target of targets) {
      const el = p.locator(target);
      const fill = () => el.evaluate((e) => getComputedStyle(e).backgroundColor);
      await p.mouse.move(0, 0);
      const before = await fill();
      await el.hover();
      if ((await fill()) === before) {
        failures++;
        console.log(`hover check (${colorScheme}): ${target} keeps its fill when hovered`);
        continue;
      }
      const { violations } = await el.evaluate((e) => window.axe.run(e, { resultTypes: ["violations"] }));
      for (const v of violations) {
        failures++;
        console.log(`axe hover ${target} (${colorScheme}): ${v.id}: ${v.help}`);
      }
      hovered++;
    }
  }
  // Forced colors: the selected filter's Highlight border, its only cue, stays when hovered.
  await p.emulateMedia({ colorScheme: "light", forcedColors: "active" });
  const on = p.locator(".filter.accent[aria-current]").first();
  const border = () => on.evaluate((e) => getComputedStyle(e).borderTopColor);
  await p.mouse.move(0, 0);
  const resting = await border();
  await on.hover();
  if ((await border()) !== resting) {
    failures++;
    console.log(`hover check: in forced colors a hovered selected filter loses its border (${resting} → ${await border()})`);
  }
  await mouse.close();
  const touch = await context.newPage();
  await touch.goto(new URL("/catalog", groupURL).href);
  const sample = touch.locator('.actions button.secondary:has-text("Modifier")').first();
  const rest = await sample.evaluate((e) => getComputedStyle(e).backgroundColor);
  await sample.tap();
  // The press fill may linger a moment after the tap: wait for the resting fill, not a delay.
  const back = await touch
    .waitForFunction(([e, fill]) => getComputedStyle(e).backgroundColor === fill, [await sample.elementHandle(), rest], { timeout: 2000 })
    .then(() => true, () => false);
  const after = await sample.evaluate((e) => getComputedStyle(e).backgroundColor);
  if (!back) {
    failures++;
    console.log(`hover check: a tapped button keeps a hover fill (${rest} → ${after})`);
  }
  await touch.close();
  console.log(`hover check: ${hovered} of ${2 * targets.length} hovered states change fill and pass axe`);
}

// The service worker under the real CSP (no bypassCSP): the group page loads, its manifest and worker
// register without a violation, and pushed messages, readable or not, each show a notification.
{
  const ctx = await browser.newContext({ storageState: { cookies: leaCookies, origins: [] } });
  const p = await ctx.newPage();
  const errors = [];
  p.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  p.on("pageerror", (e) => errors.push(e.message));
  await ctx.addInitScript(() =>
    document.addEventListener("securitypolicyviolation", (e) => console.error(`CSP: ${e.violatedDirective} ${e.blockedURI}`)),
  );
  const origin = new URL(groupURL).origin;
  await ctx.grantPermissions(["notifications"], { origin });
  await p.goto(groupURL);
  const cdp = await ctx.newCDPSession(p);
  const registered = new Promise((resolve) =>
    cdp.on("ServiceWorker.workerRegistrationUpdated", ({ registrations }) => {
      const r = registrations.find((r) => r.scopeURL === `${origin}/` && !r.isDeleted);
      if (r) resolve(r.registrationId);
    }),
  );
  await cdp.send("ServiceWorker.enable");
  const manifest = await p.evaluate(async () => {
    const m = await (await fetch(document.querySelector('link[rel="manifest"]').href)).json();
    await navigator.serviceWorker.register("/sw.js");
    await navigator.serviceWorker.ready;
    return m;
  });
  if (manifest.start_url !== new URL(groupURL).pathname) {
    failures++;
    console.log(`push: manifest start_url ${manifest.start_url}`);
  }
  const registrationId = await registered;
  // Title → the URL the notification must open: a group's news, the operator's alert, an unknown path, the fallback.
  const want = { Potes: `${origin}/c/x`, Alerte: `${origin}/status`, Ailleurs: "", Sorties: "" };
  const payloads = [
    JSON.stringify({ title: "Potes", body: "Tom va à Pomme", url: "/c/x", tag: "g1" }),
    JSON.stringify({ title: "Alerte", body: "Une salle échoue", url: "/status" }),
    JSON.stringify({ title: "Ailleurs", body: "x", url: "/statuses" }),
    "\u0000not json",
  ];
  for (const data of payloads) {
    await cdp.send("ServiceWorker.deliverPushMessage", { origin, registrationId, data });
  }
  const shown = await p.evaluate(async (n) => {
    const reg = await navigator.serviceWorker.ready;
    for (let i = 0; i < 50 && (await reg.getNotifications()).length < n; i++) await new Promise((r) => setTimeout(r, 100));
    return Object.fromEntries((await reg.getNotifications()).map((x) => [x.title, x.data.url]));
  }, payloads.length);
  if (JSON.stringify(shown, Object.keys(want).sort()) !== JSON.stringify(want, Object.keys(want).sort())) {
    failures++;
    console.log(`push: notifications shown (title → url) ${JSON.stringify(shown)}, want ${JSON.stringify(want)}`);
  }
  if (errors.length) {
    failures++;
    console.log(`push: console errors under the CSP: ${errors.join(" | ")}`);
  }
  console.log("push: service worker checked under the CSP");
  await ctx.close();
}

// Storage that throws (blocked cookies): no dot, no error, and the bell and push settings still work.
{
  const ctx = await browser.newContext({ storageState: { cookies: leaCookies, origins: [] } });
  await ctx.addInitScript(() =>
    Object.defineProperty(window, "localStorage", {
      get() {
        throw new DOMException("denied", "SecurityError");
      },
    }),
  );
  const p = await ctx.newPage();
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  await p.goto(groupURL);
  const dot = await p.$eval(".bell .dot", (d) => !d.hidden);
  await submit(p, "a.bell");
  const news = p.url();
  await submit(p, "a.gear");
  await p.waitForSelector("#push:not([hidden])");
  if (dot || errors.length || !news.endsWith("/news")) {
    failures++;
    console.log(`storage off: dot ${dot}, page errors ${JSON.stringify(errors)}, bell to ${news}`);
  }
  console.log("storage off: checked");
  await ctx.close();
}

// No Push API (an old browser): the notifications section stays hidden, « Activer » included.
{
  const ctx = await browser.newContext({ storageState: { cookies: leaCookies, origins: [] } });
  await ctx.addInitScript(() => delete window.PushManager);
  const p = await ctx.newPage();
  await p.goto(groupURL);
  await p.goto(`${groupURL}/settings`);
  await p.waitForLoadState("load");
  const shown = await p.evaluate(() => [...document.querySelectorAll("#push, #push [data-push-on]")].some((e) => e.checkVisibility()));
  if (shown) {
    failures++;
    console.log("no Push API: the notifications section shows");
  } else console.log("no Push API: checked");
  await ctx.close();
}

// Back links (back.js): history.back to the view a card or « Ajouter » was opened from, filters and scroll kept;
// opened directly, their href.
{
  const ctx = await browser.newContext({ storageState: { cookies: leaCookies, origins: [] } });
  const p = await ctx.newPage();
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  const back = async (from, opener) => {
    await p.goto(from);
    // Short pages stop before 300 px.
    const before = await p.evaluate(() => (window.scrollTo(0, 300), window.scrollY));
    // A script click: Playwright's would scroll the link into view first.
    await Promise.all([p.waitForNavigation(), p.$eval(opener, (a) => a.click())]);
    const opened = p.url();
    await Promise.all([p.waitForNavigation(), p.click("a.back")]);
    const scroll = await p.evaluate(() => window.scrollY);
    if (p.url() !== from || !before || scroll !== before) {
      failures++;
      console.log(`back: from ${from} to ${opened}, back at ${p.url()}, scroll ${scroll}; want ${from}, ${before}`);
    }
    return opened;
  };
  const concert = await back(`${groupURL}/mine`, "#concerts .card .artist a");
  await back(`${groupURL}/listings`, "a.add-top");
  // Results typed, not loaded: the URL the typing left brings them back, scrolled, the field without the focus.
  {
    await p.goto(`${groupURL}/search`);
    await p.locator("#q").pressSequentially("la");
    await p.waitForSelector("#results .card");
    const before = await p.evaluate(() => (window.scrollTo(0, 300), window.scrollY));
    await Promise.all([p.waitForNavigation(), p.$eval("#results .artist a", (a) => a.click())]);
    await Promise.all([p.waitForNavigation(), p.click("a.back")]);
    const got = await p.evaluate(() => ({ url: location.search, text: document.getElementById("q").value, cards: !!document.querySelector("#results .card"), scroll: window.scrollY, focus: document.activeElement.id }));
    const want = { url: "?q=la", text: "la", cards: true, scroll: before, focus: "" };
    if (!before || JSON.stringify(got) !== JSON.stringify(want)) {
      failures++;
      console.log(`back: to a typed search ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
    }
  }
  await p.goto(concert);
  await Promise.all([p.waitForNavigation(), p.click("a.back")]);
  if (new URL(p.url()).pathname !== new URL(groupURL).pathname || errors.length) {
    failures++;
    console.log(`back: opened directly, back at ${p.url()}, page errors ${JSON.stringify(errors)}; want the list`);
  }
  console.log("back: checked");
  await ctx.close();
}

// Page weight: everything a list loads with an empty cache, each body gzip -9'd, for a member picked in a context
// of its own (the screens above may have dropped cookies): the group page, and its longest views (past all open,
// « À l'affiche » with every import, a search matching most of it); and Sam's, with a tip where Léa has the ask.
const sam = await browser.newContext();
{
  const out = execFileSync(new URL("../bin/concerts", import.meta.url).pathname, ["device-code", "1", "Sam"], {
    env: { ...process.env, CONCERTS_DB: demoDB },
    stdio: ["ignore", "pipe", "inherit"],
  });
  const p = await sam.newPage();
  await p.goto(groupURL);
  await p.fill("#code", /^code (\d{3} \d{3})/m.exec(out.toString())[1]);
  await submit(p, 'button:has-text("Valider le code")');
  if (!(await p.$("form.banner"))) {
    console.log("page weight (tip): Sam has no tip");
    failures++;
  }
}
const samCookies = await sam.cookies();
await sam.close();
for (const [name, url, cookies = leaCookies] of [["group page", groupURL], ["tip", groupURL, samCookies], ["past=all", `${groupURL}?past=all`], ["affiche", `${groupURL}/listings`], ["search", `${groupURL}/search?q=l`]]) {
  const fresh = await browser.newContext({ storageState: { cookies, origins: [] } });
  const weightPage = await fresh.newPage();
  const sizes = {};
  const pending = [];
  weightPage.on("response", (r) => {
    if (r.request().resourceType() === "document" || /\.(css|js|svg|png|ico)$/.test(new URL(r.url()).pathname)) {
      pending.push(r.body().then((b) => (sizes[r.url()] = gzipSync(b, { level: 9 }).length)));
    }
  });
  await weightPage.goto(url, { waitUntil: "networkidle" });
  await Promise.all(pending);
  if (!(await weightPage.content()).includes("Ajouter une sortie")) {
    console.log(`page weight (${name}): not the group's list`);
    failures++;
  }
  // Headless Chromium skips favicons; fetch the declared icons explicitly.
  for (const href of await weightPage.$$eval("link[rel=icon]", (ls) => ls.map((l) => l.href))) {
    sizes[href] = gzipSync(await (await weightPage.request.get(href)).body(), { level: 9 }).length;
  }
  await fresh.close();
  const weight = Object.values(sizes).reduce((a, b) => a + b, 0);
  console.log(`page weight (${name}): ${weight} bytes gzip -9 (${Object.keys(sizes).length} files, limit ${maxWeight})`);
  if (weight >= Number(maxWeight)) failures++;
}
await browser.close();

if (only.length) console.log(`ONLY: axe ran on ${only.length} of ${screens.length} screens; a full run is needed before merging`);
if (failures) {
  console.log(`${failures} failure(s)`);
  process.exit(1);
}
