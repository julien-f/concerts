// Renders the link-preview and app icon PNGs from their SVG sources into internal/web/static/; rerun after editing a source.
// Usage: node scripts/og-image.mjs [tools dir], by default the main checkout's bin/tools (installed by `make verify-ui`).
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";

// Shared by every worktree, as scripts/ui-lib.sh computes it.
const tools =
  process.argv[2] ??
  `${execFileSync("git", ["rev-parse", "--path-format=absolute", "--git-common-dir"], { cwd: new URL(".", import.meta.url).pathname, encoding: "utf8" }).trim()}/../bin/tools`;
process.env.PLAYWRIGHT_BROWSERS_PATH ??= `${tools}/browsers`;
const { chromium } = createRequire(`${tools}/node_modules/`)("playwright-core");
const dir = new URL("..", import.meta.url).pathname;

const browser = await chromium.launch();
// [PNG, SVG source, size]: the home-screen icons scale apple-touch-icon.svg, whose ticket sits in
// the 80 % circle a maskable icon keeps; the badge keeps its transparency.
for (const [name, source, width, height] of [
  ["og", "og", 1200, 630],
  ["apple-touch-icon", "apple-touch-icon", 180, 180],
  ["icon-192", "apple-touch-icon", 192, 192],
  ["icon-512", "apple-touch-icon", 512, 512],
  ["badge", "badge", 96, 96],
]) {
  const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
  const svg = readFileSync(`${dir}scripts/${source}.svg`, "utf8").replace(/width="\d+" height="\d+"/, `width="${width}" height="${height}"`);
  await page.setContent(`<body style="margin:0;background:transparent">${svg}`);
  await page.screenshot({ path: `${dir}internal/web/static/${name}.png`, omitBackground: name === "badge" });
}
await browser.close();
