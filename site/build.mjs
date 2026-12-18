// Builds the site: pages/*.html (a front-matter block, then the page's own HTML)
// are wrapped in layout.html and written to ../dist/<path>/index.html, next to the
// copied assets. The terminal windows come from the CLI's golden files, so what
// the site shows is what the command prints.
//
//   node build.mjs            -> ../dist
//   SITE_URL=https://vramless.com BUILD=<commit> node build.mjs
import { cpSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "..");
const dist = join(root, "dist");
const siteUrl = (process.env.SITE_URL || "https://vramless.com").replace(/\/$/, "");
const build = process.env.BUILD || process.env.GITHUB_SHA || "local";

export const TAGLINE = "Big models, your cloud, zero idle cost.";
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

// ---- terminal windows from golden files ------------------------------------

// The text a golden file shows on the site: the goldens keep "<tagline>" where
// the banner prints the tagline.
export function goldenText(name) {
  const file = join(root, "cmd", "vramless", "testdata", name);
  return readFileSync(file, "utf8").replace("<tagline>", TAGLINE).replace(/\s+$/, "");
}

// Colors a line the way the CLI's terminal output is colored: green ticks,
// red crosses, an accent for the next command, dim for the rest of a row.
function colorLine(line) {
  let s = esc(line);

  s = s.replace(/^(\s*)(✓)( .*)$/, '$1<span class="ok">$2</span>$3');
  s = s.replace(/^(\s*)(✗)( .*)$/, '$1<span class="bad">$2</span>$3');
  s = s.replace(/^(\s*)(→)( .*)$/, '$1<span class="acc">$2$3</span>');
  s = s.replace(/^(\s*)(Next:)( .*)$/, '$1<span class="dim">$2</span><span class="acc">$3</span>');
  s = s.replace(/([╭╰│╮╯─]+)/g, '<span class="box">$1</span>');
  s = s.replace(/(🟢|🔴)/g, (m) => `<span class="dot">${m}</span>`);
  if (/^\s{2}Big models, your cloud/.test(line)) s = `<span class="dim">${s}</span>`;
  return s;
}

function terminal(name, title, label) {
  const text = goldenText(name);
  // The banner's rows are one block, so they sit tight together.
  const lines = text.split("\n");
  const isArt = (l) => /█/.test(l) && /^[ █╗╔═╝║╚]+$/.test(l);
  const out = [];
  for (let i = 0; i < lines.length; i++) {
    if (isArt(lines[i]) || (out.length && out.at(-1).art && /^[ █╗╔═╝║╚]+$/.test(lines[i]) && lines[i].trim())) {
      let j = i;
      while (j < lines.length && /^[ █╗╔═╝║╚]+$/.test(lines[j]) && lines[j].trim()) j++;
      out.push({ art: true, html: `<span class="artblock">${lines.slice(i, j).map(esc).join("\n")}\n</span>` });
      i = j - 1;
    } else out.push({ html: colorLine(lines[i]) });
  }
  // A block element needs no newline after it.
  const body = out.map((o, i) => o.html + (o.art || i === out.length - 1 ? "" : "\n")).join("");
  return `<figure class="terminal" data-golden="${name}">
  <div class="bar"><i></i><i></i><i></i><span>${esc(title)}</span></div>
  <pre role="img" aria-label="${esc(label)}">${body}</pre>
</figure>`;
}

// ---- pages -------------------------------------------------------------------

function parse(file) {
  const src = readFileSync(file, "utf8");
  const m = src.match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/);
  if (!m) throw new Error(`${file}: no front matter`);
  const meta = {};
  for (const line of m[1].split("\n")) {
    const i = line.indexOf(":");
    meta[line.slice(0, i).trim()] = line.slice(i + 1).trim();
  }
  for (const k of ["title", "description", "path"]) if (!meta[k]) throw new Error(`${file}: front matter lacks ${k}`);
  return { meta, body: m[2] };
}

function render(layout, { meta, body }) {
  const content = body.replace(/\{\{terminal ([^|}]+)\|([^|}]+)\|([^}]+)\}\}/g, (_, n, t, l) => terminal(n.trim(), t.trim(), l.trim()));
  const url = siteUrl + meta.path;
  const nav = readFileSync(join(here, "partials", "nav.html"), "utf8");
  const footer = readFileSync(join(here, "partials", "footer.html"), "utf8");
  const fill = (s) =>
    s
      .replaceAll("{{title}}", esc(meta.title))
      .replaceAll("{{description}}", esc(meta.description))
      .replaceAll("{{url}}", url)
      .replaceAll("{{site}}", siteUrl)
      .replaceAll("{{build}}", build)
      .replaceAll("{{class}}", meta.class || "")
      .replaceAll("{{robots}}", meta.robots || "index,follow");
  let html = fill(layout).replace("{{nav}}", nav).replace("{{footer}}", footer).replace("{{content}}", content);
  // the current page in the nav
  html = html.replace(new RegExp(`(<a href="${meta.path.replace(/[/]/g, "\\/")}")`), '$1 aria-current="page"');
  return html;
}

export function buildSite() {
  rmSync(dist, { recursive: true, force: true });
  mkdirSync(dist, { recursive: true });
  cpSync(join(here, "assets"), join(dist, "assets"), { recursive: true });
  const layout = readFileSync(join(here, "layout.html"), "utf8");
  const pages = [];
  for (const f of readdirSync(join(here, "pages")).filter((f) => f.endsWith(".html")).sort()) {
    const page = parse(join(here, "pages", f));
    const out = page.meta.path === "/404.html" ? join(dist, "404.html") : join(dist, page.meta.path, "index.html");
    mkdirSync(dirname(out), { recursive: true });
    writeFileSync(out, render(layout, page));
    pages.push(page.meta);
  }
  const live = pages.filter((p) => p.path !== "/404.html");
  writeFileSync(
    join(dist, "sitemap.xml"),
    `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${live.map((p) => `  <url><loc>${siteUrl}${p.path}</loc></url>`).join("\n")}\n</urlset>\n`,
  );
  writeFileSync(join(dist, "robots.txt"), `User-agent: *\nAllow: /\nSitemap: ${siteUrl}/sitemap.xml\n`);
  return pages;
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const pages = buildSite();
  console.log(`built ${pages.length} pages into ${dist}`);
}
