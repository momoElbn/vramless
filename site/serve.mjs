// A local static server for ../dist, answering like CloudFront: /x/ is /x/index.html,
// and a missing path is the 404 page. The Content-Security-Policy is the production one.
import { createServer } from "node:http";
import { readFileSync, existsSync, statSync } from "node:fs";
import { dirname, extname, join, normalize, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const dist = resolve(here, "..", "dist");
// csp.txt holds one directive per line; CloudFront sends the same policy (deploy/terraform/site/headers.tf).
export const CSP = readFileSync(join(here, "csp.txt"), "utf8").split("\n").map((l) => l.trim()).filter(Boolean).join("; ");
const types = { ".html": "text/html; charset=utf-8", ".css": "text/css", ".js": "text/javascript", ".svg": "image/svg+xml", ".png": "image/png", ".txt": "text/plain", ".xml": "application/xml" };

export function serve(port = 4173) {
  const server = createServer((req, res) => {
    let p = normalize(decodeURIComponent(new URL(req.url, "http://x").pathname));
    let file = join(dist, p);
    if (!file.startsWith(dist)) { res.writeHead(403).end(); return; }
    if (existsSync(file) && statSync(file).isDirectory()) file = join(file, "index.html");
    let status = 200;
    if (!existsSync(file)) { file = join(dist, "404.html"); status = 404; }
    res.writeHead(status, {
      "content-type": types[extname(file)] || "application/octet-stream",
      "content-security-policy": CSP,
      "x-content-type-options": "nosniff",
      "referrer-policy": "strict-origin-when-cross-origin",
    });
    res.end(readFileSync(file));
  });
  return new Promise((ok) => server.listen(port, "127.0.0.1", () => ok(server)));
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  await serve(Number(process.env.PORT) || 4173);
  console.log("http://127.0.0.1:" + (process.env.PORT || 4173));
}
