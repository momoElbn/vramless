// Static checks of the built site (../dist): the things that must hold on every page
// before it goes to S3. Plain Node, no dependencies.
//
//   node build.mjs && node check.mjs
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, resolve, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { TAGLINE, goldenText } from "./build.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "..");
const dist = join(root, "dist");
const problems = [];
const bad = (page, msg) => problems.push(`${page}: ${msg}`);

const walk = (d) => readdirSync(d).flatMap((f) => (statSync(join(d, f)).isDirectory() ? walk(join(d, f)) : [join(d, f)]));
const files = walk(dist);
const pages = files.filter((f) => f.endsWith(".html"));
const name = (f) => "/" + relative(dist, f).replaceAll("\\", "/").replace(/index\.html$/, ""); // "/" on Windows too

// ---- required files and size budgets ------------------------------------------
for (const f of ["index.html", "404.html", "privacy/index.html", "product/index.html", "models/index.html", "how-it-works/index.html", "install/index.html", "open-source/index.html", "sitemap.xml", "robots.txt", "assets/site.css", "assets/site.js", "assets/favicon.svg", "assets/logo.svg", "assets/og-image.png", "assets/opencode-handover.webp"]) {
  if (!existsSync(join(dist, f))) bad(f, "missing from the build");
}
const size = (f) => statSync(join(dist, f)).size;
for (const [f, max] of [["assets/site.css", 40_000], ["assets/site.js", 10_000], ["assets/opencode-handover.webp", 200_000]]) if (existsSync(join(dist, f)) && size(f) > max) bad(f, `${size(f)} bytes, over the ${max} budget`);
for (const f of pages) if (statSync(f).size > 120_000) bad(name(f), "over 120 KB");
const total = files.reduce((n, f) => n + statSync(f).size, 0);
if (total > 1_500_000) bad("dist", `${total} bytes in all, over 1.5 MB`);

// ---- every page --------------------------------------------------------------------
const ids = new Map(); // page -> ids
const html = new Map();
for (const f of pages) {
  const src = readFileSync(f, "utf8");
  html.set(name(f), src);
  ids.set(name(f), new Set([...src.matchAll(/\sid="([^"]+)"/g)].map((m) => m[1])));
}

const attr = (s, a) => [...s.matchAll(new RegExp(`\\s${a}="([^"]*)"`, "g"))].map((m) => m[1]);
const strip = (s) => s.replace(/<(script|style)[\s\S]*?<\/\1>/g, "").replace(/<[^>]+>/g, " ");

for (const [page, src] of html) {
  const is404 = page === "/404.html";
  const title = (src.match(/<title>([^<]*)<\/title>/) || [])[1] || "";
  if (!title || title.length > 70) bad(page, `title is ${title.length} characters: ${title}`);
  const desc = (src.match(/<meta name="description" content="([^"]*)"/) || [])[1] || "";
  if (desc.length < 40 || desc.length > 220) bad(page, `description is ${desc.length} characters`);
  const h1 = (src.match(/<h1[\s>]/g) || []).length;
  if (h1 !== 1) bad(page, `${h1} <h1> elements, want 1`);
  if (!/<html lang="en">/.test(src)) bad(page, "no lang on <html>");
  if (!/<meta name="viewport"/.test(src)) bad(page, "no viewport meta");
  if (!/<meta name="build" content="[^"]+">/.test(src)) bad(page, "no build meta");
  if (!is404) {
    if (!/<link rel="canonical" href="https?:\/\/[^"]+">/.test(src)) bad(page, "no canonical link");
    for (const p of ["og:title", "og:description", "og:url", "og:image"]) if (!src.includes(`property="${p}"`)) bad(page, `no ${p}`);
  }
  // the CSP allows 'self' only: no inline script or style, no third parties
  if (/<script(?![^>]*\ssrc=)[^>]*>/.test(src)) bad(page, "inline <script>");
  if (/<style[\s>]/.test(src)) bad(page, "inline <style>");
  if (/\sstyle="/.test(src)) bad(page, "style attribute (the CSP blocks it)");
  if (/\son[a-z]+="/.test(src)) bad(page, "inline event handler");
  for (const u of [...attr(src, "src"), ...attr(src, "href")].filter((u) => /^(https?:)?\/\//.test(u))) {
    const tag = src.match(new RegExp(`<([a-z]+)[^>]*(?:src|href)="${u.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}"`));
    if (tag && tag[1] !== "a" && tag[1] !== "link") bad(page, `third-party resource ${u}`);
    if (tag && tag[1] === "link" && !/rel="canonical"/.test(src.slice(src.indexOf(u) - 60, src.indexOf(u)))) bad(page, `third-party <link> ${u}`);
  }
  if (!/<a class="skip"/.test(src)) bad(page, "no skip link");
  for (const m of src.matchAll(/<img\b[^>]*>/g)) if (!/\salt="/.test(m[0])) bad(page, "an <img> without alt");

  // links and anchors
  for (const u of [...attr(src, "href"), ...attr(src, "src")]) {
    if (/^(https?:|mailto:|data:)/.test(u) || u === "") continue;
    const [path, frag] = u.split("#");
    let target = path === "" ? page : path;
    if (!target.startsWith("/")) { bad(page, `relative link ${u}`); continue; }
    const file = target.endsWith("/") ? join(dist, target, "index.html") : join(dist, target);
    if (!existsSync(file)) { bad(page, `broken link ${u}`); continue; }
    if (frag && file.endsWith(".html") && !ids.get(name(file))?.has(frag)) bad(page, `no #${frag} on ${target}`);
  }

  // terminals show exactly what the golden file holds
  for (const m of src.matchAll(/<figure class="terminal" data-golden="([^"]+)">[\s\S]*?<pre[^>]*>([\s\S]*?)<\/pre>/g)) {
    const shown = m[2].replace(/<[^>]+>/g, "").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&");
    const norm = (s) => s.split("\n").map((l) => l.replace(/\s+$/, "")).join("\n").trim();
    if (norm(shown) !== norm(goldenText(m[1]))) bad(page, `the terminal for ${m[1]} differs from the golden file`);
  }

  // the sources of the figures stay in the markup (data-source) and in the repository; the pages don't link them
  // (open-source.html points at the folder once)
  if (!page.includes("open-source") && /href="[^"]*bench\/results/.test(src)) bad(page, "links a result file; the figures keep it in data-source only");
  const topbar = src.match(/<nav id="menu"[^>]*>\s*<ul>[\s\S]*?<\/ul>/);
  if (topbar && topbar[0].includes('href="/install/"')) bad(page, "the top bar lists Install: the Get started button is that page");

  // numbers: a measured figure names the file it comes from
  const body = src.replace(/<figure class="terminal"[\s\S]*?<\/figure>/g, "");
  for (const m of body.matchAll(/data-source="([^"]+)"([^>]*)>([^<]*)</g)) {
    const [, file, rest, text] = m;
    if (!/^(bench|evals)\/results\/[\w.-]+\.json$/.test(file)) { bad(page, `data-source ${file} isn't a results file`); continue; }
    const path = join(root, file);
    if (!existsSync(path)) { bad(page, `data-source ${file} doesn't exist`); continue; }
    if (/data-derived/.test(rest)) continue;
    const nums = [...readFileSync(path, "utf8").matchAll(/-?\d+(?:\.\d+)?/g)].map((n) => Number(n[0]));
    for (const n of text.replace(/,/g, "").match(/\d+(?:\.\d+)?/g) || []) {
      const v = Number(n);
      if (!nums.some((x) => Math.abs(x - v) <= Math.max(0.5, Math.abs(v) * 0.005))) bad(page, `${text.trim()} isn't in ${file}`);
    }
  }
  const unmarked = strip(body.replace(/<[^>]*data-source=[^>]*>[^<]*</g, "<")).replace(/<code>[^<]*<\/code>/g, "");
  for (const re of [/\$\s?\d/, /\d\s*(?:tokens?|tok)\s*(?:a second|\/\s*s)/i, /\d\s*(?:µs|microseconds)/i]) {
    const hit = unmarked.match(re);
    if (hit) bad(page, `a figure outside any data-source: …${unmarked.slice(Math.max(0, hit.index - 30), hit.index + 30).replace(/\s+/g, " ")}…`);
  }
}

// ---- the quickstart is the README's -------------------------------------------------
const commands = (text) => text.split("\n").map((l) => l.replace(/<[^>]+>/g, "").replace(/&gt;/g, ">").trim()).filter((l) => l.startsWith("$ ")).map((l) => l.replace(/\s+#.*$/, ""));
const readme = readFileSync(join(root, "README.md"), "utf8");
const block = (readme.match(/## Quickstart[\s\S]*?```sh\n([\s\S]*?)```/) || [])[1];
if (!block) bad("README.md", "no Quickstart section with a ```sh block");
else {
  const want = block.split("\n").filter((l) => l.trim() && !l.startsWith("#")).map((l) => "$ " + l.trim());
  for (const p of ["/install/", "/"]) {
    const m = html.get(p)?.match(/<div class="cmd"[^>]*>([\s\S]*?)<\/div>/);
    // The install guide always shows the quickstart; the home page shows it
    // only if it has one, and then it must be the README's.
    if (p === "/" && !m) continue;
    const got = m ? commands(m[1]) : [];
    if (JSON.stringify(got) !== JSON.stringify(want)) bad(p, `the quickstart is ${JSON.stringify(got)}, the README's is ${JSON.stringify(want)}`);
  }
}

// ---- the models page is the catalog's ------------------------------------------------
{
  const catalog = readFileSync(join(root, "models", "catalog.yaml"), "utf8");
  const [gpu, frontier] = catalog.split(/^(?:retired|fallbacks):$/m).filter((_, i) => i !== 1);
  const rows = [...(html.get("/models/") || "").matchAll(/<tr>[\s\S]*?<\/tr>/g)].map((m) => m[0]);
  // each GPU model sits in its own tier's block
  const tiers = new Map((html.get("/models/") || "").split(/<div class="tier" id="/).slice(1).map((b) => [b.match(/^[^"]+/)[0], b.split("</table>")[0]]));
  const want = new Set();
  const check = (id, entry, coming) => {
    want.add(id);
    const row = rows.find((r) => r.includes(`<code>${id}</code>`));
    if (!row) return bad("/models/", `no row for ${id}, which the catalog has`);
    const tier = (entry.match(/^    tier: (\w+)/m) || [])[1];
    if (tier && !tiers.get(tier)?.includes(`<code>${id}</code>`)) bad("/models/", `${id} isn't under the ${tier} tier`);
    if (coming !== row.includes(">Coming<")) bad("/models/", `${id} is ${coming ? "" : "not "}waiting for its live check in the catalog`);
    const context = (entry.match(/^    context: (\d+)/m) || [])[1];
    if (context && !row.includes(Number(context).toLocaleString("en-US"))) bad("/models/", `${id}'s context isn't the catalog's ${context}`);
  };
  for (const e of gpu.split(/^  - id: /m).slice(1)) if (!/^    tier: trial/m.test(e)) check(e.match(/^\S+/)[0], e, !/^    image:/m.test(e));
  for (const e of (frontier || "").split(/^  (?=[a-z][\w.-]*:$)/m).slice(1)) check(e.match(/^[^:]+/)[0], e, false);
  const gone = [...catalog.matchAll(/^  ([a-z][\w.-]*): \{ name: ([^,]+), end_of_life:/gm)];
  for (const [page, src] of html) for (const [, , n] of gone) if (new RegExp(`${n.replaceAll(".", "\\.")}(?![.\\d])`).test(strip(src))) bad(page, `names ${n}, which AWS retires from Bedrock`);
  if (!gone.length) bad("models/catalog.yaml", "no retired models read");
  if (want.size < 2) bad("models/catalog.yaml", "no models read");
  for (const r of rows) {
    const id = (r.match(/<code>([^<]+)<\/code>/) || [])[1];
    if (id && !want.has(id)) bad("/models/", `${id} isn't in the catalog`);
  }
}

// ---- the tagline is the CLI's -------------------------------------------------------
const ui = readFileSync(join(root, "internal", "ui", "ui.go"), "utf8");
if (!ui.includes(`const tagline = "${TAGLINE}"`)) bad("build.mjs", "the tagline differs from internal/ui/ui.go");

if (problems.length) {
  console.error(problems.map((p) => "✗ " + p).join("\n"));
  console.error(`\n${problems.length} problem(s)`);
  process.exit(1);
}
console.log(`✓ ${pages.length} pages, ${files.length} files, ${total} bytes: all checks pass`);
