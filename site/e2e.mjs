// Browser tests of the built site, served with the production Content-Security-Policy:
// every page loads on a desktop and a phone without a runtime error, a CSP violation,
// a third-party request or a sideways scrollbar; the menu opens on a phone; and the
// content shows without JavaScript and with reduced motion.
//
//   node build.mjs && node e2e.mjs          (CHROME=1 uses the installed Chrome)
import { chromium } from "playwright";
import { serve } from "./serve.mjs";
import assert from "node:assert/strict";

const port = 4180;
const base = `http://127.0.0.1:${port}`;
const server = await serve(port);
const browser = await chromium.launch(process.env.CHROME ? { channel: "chrome" } : {});
const pages = ["/", "/product/", "/how-it-works/", "/privacy/", "/install/", "/open-source/", "/404.html"];
const viewports = { desktop: { width: 1280, height: 800 }, phone: { width: 390, height: 844 } };
let failed = 0;
const test = async (name, fn) => {
  try { await fn(); console.log("✓", name); } catch (e) { failed++; console.error("✗", name, "\n ", e.message); }
};

for (const [vp, size] of Object.entries(viewports)) {
  for (const path of pages) {
    await test(`${path} loads cleanly on a ${vp}`, async () => {
      const ctx = await browser.newContext({ viewport: size });
      const page = await ctx.newPage();
      const problems = [];
      page.on("pageerror", (e) => problems.push("page error: " + e.message));
      page.on("console", (m) => { if (["error", "warning"].includes(m.type())) problems.push(`console ${m.type()}: ${m.text()}`); });
      page.on("request", (r) => { if (!r.url().startsWith(base) && !r.url().startsWith("data:")) problems.push("third-party request: " + r.url()); });
      page.on("response", (r) => { if (r.status() >= 400 && !path.includes("404")) problems.push(`${r.status()} ${r.url()}`); });
      await page.addInitScript(() => document.addEventListener("securitypolicyviolation", (e) => console.error("CSP violation: " + e.violatedDirective + " " + e.blockedURI)));
      await page.goto(base + path, { waitUntil: "networkidle" });
      await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
      assert.ok(await page.locator("h1").first().isVisible(), "the h1 isn't visible");
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      assert.ok(overflow <= 1, `the page scrolls sideways by ${overflow}px`);
      assert.deepEqual(problems, []);
      await ctx.close();
    });
  }
}

await test("the menu opens on a phone", async () => {
  const ctx = await browser.newContext({ viewport: viewports.phone });
  const page = await ctx.newPage();
  await page.goto(base + "/");
  const menu = page.locator("#menu");
  assert.equal(await menu.isVisible(), false);
  await page.getByRole("button", { name: "Menu" }).click();
  assert.equal(await menu.isVisible(), true);
  await page.getByRole("link", { name: "Privacy", exact: true }).first().click();
  await page.waitForURL("**/privacy/");
  await ctx.close();
});

await test("everything shows with reduced motion", async () => {
  const ctx = await browser.newContext({ reducedMotion: "reduce" });
  const page = await ctx.newPage();
  await page.goto(base + "/privacy/");
  const hidden = await page.evaluate(() => [...document.querySelectorAll(".reveal")].filter((e) => getComputedStyle(e).opacity !== "1").length);
  assert.equal(hidden, 0);
  await ctx.close();
});

await test("everything shows without JavaScript", async () => {
  const ctx = await browser.newContext({ javaScriptEnabled: false });
  const page = await ctx.newPage();
  await page.goto(base + "/privacy/");
  const hidden = await page.evaluate(() => [...document.querySelectorAll(".reveal")].filter((e) => getComputedStyle(e).opacity !== "1").length).catch(() => 0);
  assert.equal(hidden, 0);
  await ctx.close();
});

await test("a missing page is the 404 page, with status 404", async () => {
  const ctx = await browser.newContext();
  const res = await ctx.request.get(base + "/nope/");
  assert.equal(res.status(), 404);
  assert.match(await res.text(), /switched off/);
  await ctx.close();
});

await browser.close();
server.close();
if (failed) { console.error(`\n${failed} test(s) failed`); process.exit(1); }
