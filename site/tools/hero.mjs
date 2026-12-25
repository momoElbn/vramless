// Renders docs/assets/hero.png, the picture at the top of the README, from the CLI's
// golden file, so it shows what the command prints. Run it after that output changes.
//   node tools/hero.mjs        (CHROME=1 uses the installed Chrome)
import { chromium } from "playwright";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { goldenText } from "../build.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;");
const lines = goldenText("up_cards_terminal.golden.txt").split("\n");
const shown = lines.slice(0, lines.findIndex((l) => l.includes("Account ready")) + 1);
const isArt = (l) => /^[ █╗╔═╝║╚]+$/.test(l) && l.trim();
const color = (l) => esc(l).replace(/([╭╰│╮╯─]+)/g, "<i>$1</i>").replace("✓", '<b class="ok">✓</b>');
const art = shown.filter(isArt).join("\n");
const rest = shown.filter((l) => !isArt(l));
const tagline = rest.findIndex((l) => l.includes("Big models"));
rest[tagline] = `<span class="dim">${esc(rest[tagline])}</span>`;
const body = rest.map((l, i) => (i === tagline ? l : color(l))).join("\n").replace(/^\n+/, "");

const html = `<!DOCTYPE html><meta charset="utf-8"><style>
* { margin: 0; box-sizing: border-box; }
body { width: 952px; background: transparent; }
.win { background: #1a1a1c; border-radius: 14px; overflow: hidden; border: 1px solid #3a3a3e; color: #ececf0; }
.bar { height: 40px; background: #29292c; border-bottom: 1px solid #3a3a3e; display: flex; align-items: center; gap: 8px; padding: 0 16px; position: relative; }
.bar u { width: 12px; height: 12px; border-radius: 50%; }
.bar span { position: absolute; inset: 0; text-align: center; line-height: 40px; font: 13px/40px -apple-system, "Segoe UI", sans-serif; color: #a0a0a8; }
pre { font-family: Menlo, "DejaVu Sans Mono", monospace; }
.art { padding: 26px 0 0 26px; font-size: 14px; line-height: 14px; color: #5b9bff; }
.out { padding: 10px 26px 26px; font-size: 14px; line-height: 21px; }
.dim { color: #8b8b95; } i { font-style: normal; color: #6b6b75; } .ok { color: #3ecf8e; }
</style><div class="win"><div class="bar"><u style="background:#ff5f57"></u><u style="background:#febc2e"></u><u style="background:#28c840"></u>
<span>vramless up --tier budget --hybrid ergo --dry-run</span></div><pre class="art">${art}</pre><pre class="out">${body}</pre></div>`;

const browser = await chromium.launch(process.env.CHROME ? { channel: "chrome" } : {});
const page = await browser.newPage({ viewport: { width: 952, height: 400 }, deviceScaleFactor: 2 });
await page.setContent(html);
await page.locator(".win").screenshot({ path: join(here, "..", "..", "docs", "assets", "hero.png"), omitBackground: true });
await browser.close();
console.log("wrote docs/assets/hero.png");
