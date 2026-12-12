// Builds phone mockup boards (see scripts/mockup): each phone is a demo page's markup, made static, under style.css
// scoped to `.ph` (dark mode as `.ph.dark`); `.is-hover` and `.is-active` stand for hover and press. Boards are
// pages without iframes, since a frame's dark mode cannot be forced.
import { createRequire } from "node:module";
import { readFileSync, writeFileSync } from "node:fs";

const [tools, groupURL, specPath, cssPath, out] = process.argv.slice(2);
const require = createRequire(`${tools}/node_modules/`);
const { chromium } = require("playwright-core");
const { phones, boards } = await import(specPath);

const fail = (msg) => {
  throw new Error(msg);
};

// Removes the block opened by `head` (an at-rule or a selector) and returns [css without it, the block's body].
const dropBlock = (css, head) => {
  const i = css.indexOf(head);
  if (i < 0) fail(`style.css: no ${head}`);
  const j = css.indexOf("{", i);
  for (let k = j, depth = 0; k < css.length; k++) {
    depth += css[k] === "{" ? 1 : css[k] === "}" ? -1 : 0;
    if (depth === 0) return [css.slice(0, i) + css.slice(k + 1), css.slice(j + 1, k)];
  }
  fail(`style.css: ${head} never closes`);
};

// style.css as a 390 px phone sees it, every rule under `.ph`: the phone-only block applies, the wide and
// accessibility ones do not, and its fixed bar stays inside the phone.
const scopedCSS = (css) => {
  css = css.replace(":root {", ".ph {");
  let dark, phone;
  [css, dark] = dropBlock(css, "@media (prefers-color-scheme: dark)");
  css = css.replace("body {", ".ph {");
  for (const head of ["@media (width >= 48rem)", "@media not (any-pointer: coarse)", "@media (prefers-reduced-motion", "@media (forced-colors"]) {
    [css] = dropBlock(css, head);
  }
  [css, phone] = dropBlock(css, "@media (width < 48rem) and (height >= 32rem)");
  phone = phone.replace(/(html|body):has\(\.add-bar\) \{[^}]*\}[^\n]*\n/g, "").replaceAll("position: fixed;", "position: absolute;");
  return css + phone + dark.replace(":root {", ".ph.dark {");
};

const frozen = (css) => css.replaceAll(":hover", ":is(:hover,.is-hover)").replaceAll(":active", ":is(:active,.is-active)");

// Runs in the page on the HTML as served (no script ran on it): the body, trimmed, changed by the spec's steps,
// then made inert.
const snapshot = ([served, steps]) => {
  const root = new DOMParser().parseFromString(served, "text/html").body;
  for (const e of root.querySelectorAll("#answer-status, script, .foot, input[type=hidden]")) e.remove();
  const text = (e) => e.textContent.replace(/\s+/g, " ").trim();
  const h = {
    one: (sel) => root.querySelector(sel) ?? fail(`no ${sel}`),
    byText: (sel, start) => [...root.querySelectorAll(sel)].find((e) => text(e).startsWith(start)) ?? fail(`no ${sel} « ${start} »`),
    add: (e, cls) => e.classList.add(cls),
    html: (s) => document.createRange().createContextualFragment(s),
  };
  function fail(msg) {
    throw new Error(msg);
  }
  for (const step of steps) (0, eval)(`(${step})`)(root, h);
  for (const f of root.querySelectorAll("form")) {
    const div = document.createElement("div");
    for (const a of f.attributes) if (a.name !== "method" && a.name !== "action") div.setAttribute(a.name, a.value);
    div.append(...f.childNodes);
    f.replaceWith(div);
  }
  for (const a of root.querySelectorAll("a")) a.setAttribute("href", "#");
  for (const b of root.querySelectorAll("button")) {
    b.type = "button";
    for (const a of ["formaction", "formnovalidate", "popovertarget"]) b.removeAttribute(a);
  }
  for (const e of root.querySelectorAll("*")) {
    for (const a of [...e.attributes]) if (a.name.startsWith("data-hx")) e.removeAttribute(a.name);
  }
  return ["svg.sprite", "header.top", "main"].map((sel) => h.one(sel).outerHTML).join("");
};

const FRAME = `
.board{padding:40px;display:flex;flex-direction:column;gap:20px;font-family:system-ui,sans-serif;background:#d8d2c8;color:#1f1a17}
.board>h1{margin:0;font-size:40px;line-height:1.05}
.board>.sub{margin:0;font-size:17px;max-width:90ch;line-height:1.4}
.row{display:flex;gap:32px;align-items:flex-start}
.col{display:flex;flex-direction:column;gap:6px}
.col>span{font-size:15px;font-weight:600}
.col>small{font-size:13px;color:#4a423b;height:18px;margin-bottom:4px}
.ph{position:relative;width:390px;height:844px;overflow:hidden;border-radius:28px;box-shadow:0 0 0 1px rgb(0 0 0 / 15%)}
.ph.bottom{display:flex;flex-direction:column;justify-content:flex-end;padding-bottom:16px;box-sizing:border-box}
.ph .sprite{position:absolute}
`;
const W = 40 * 2 + phones.length * 390 + (phones.length - 1) * 32;
const H = 40 * 2 + 140 + 20 + 50 + 844;
const esc = (s) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;");

// The board as a canvas artboard (`.dc.html`: x-dc wrapper and its preview size).
const boardHTML = (b, css, phonesHTML) => `<!doctype html>
<html lang="fr">
<head>
<meta charset="utf-8">
<title>${esc(b.title)}</title>
<script src="./support.js"></script>
</head>
<body>
<x-dc>
<helmet>
<style>
body{margin:0}
${css}
${FRAME}
</style>
</helmet>
<div class="board" style="width: ${W}px; height: ${H}px; box-sizing: border-box">
<h1>${esc(b.title)}</h1>
<p class="sub">${esc(b.sub ?? "")}</p>
<div class="row">${phonesHTML}</div>
</div>
</x-dc>
<script type="text/x-dc" data-dc-script data-props='{"$preview":{"width":${W},"height":${H}}}'>
class Component extends DCLogic {
renderVals() {
return {};
}
}
</script>
</body>
</html>
`;

// The same board as a plain page, for a local look.
const plain = (html) =>
  html
    .replace('<script src="./support.js"></script>', "")
    .replace(/<script type="text\/x-dc"[\s\S]*?<\/script>/, "")
    .replace(/<\/?(x-dc|helmet)>/g, "");

const base = scopedCSS(readFileSync(cssPath, "utf8"));
const browser = await chromium.launch();
try {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, bypassCSP: true, hasTouch: true });
  const page = await context.newPage();
  await page.goto(groupURL);
  await Promise.all([page.waitForNavigation(), page.click('button:has-text("Léa")')]);
  // Tapping a name asks « Tu es bien … ? » first.
  await Promise.all([page.waitForNavigation(), page.click('button:has-text("Oui, je suis Léa")')]);
  for (const b of boards) {
    let row = "";
    for (const ph of phones) {
      const served = await (await page.goto(groupURL + ph.path)).text();
      const steps = [b.markup?.[ph.path], ph.state].filter(Boolean).map(String);
      const markup = await page.evaluate(snapshot, [served, steps]).catch((e) => fail(`${b.file}, ${ph.path}: ${e.message.split("\n")[0]}`));
      const cls = ["ph", ph.dark && "dark", ph.bottom && "bottom"].filter(Boolean).join(" ");
      row += `<div class="col"><span>${esc(ph.label)}</span><small>${esc(ph.caption ?? "")}</small><div class="${cls}">${markup}</div></div>`;
    }
    const html = boardHTML(b, frozen(base + (b.css ?? "")), row);
    writeFileSync(`${out}/${b.file}`, html);
    await page.setViewportSize({ width: W, height: H });
    await page.setContent(plain(html));
    await page.screenshot({ path: `${out}/${b.file}.png` });
    await page.setViewportSize({ width: 390, height: 844 });
    console.log(`${out}/${b.file} (+ .png)`);
  }
} finally {
  await browser.close();
}
