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
const pages = ["/", "/product/", "/models/", "/how-it-works/", "/privacy/", "/install/", "/open-source/", "/404.html"];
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

await test("the phone menu closes on Escape and on a tap outside it", async () => {
  const ctx = await browser.newContext({ viewport: viewports.phone, hasTouch: true });
  const page = await ctx.newPage();
  await page.goto(base + "/");
  const menu = page.locator("#menu");
  await page.getByRole("button", { name: "Menu" }).click();
  assert.equal(await menu.isVisible(), true);
  await page.keyboard.press("Escape");
  assert.equal(await menu.isVisible(), false);
  await page.getByRole("button", { name: "Menu" }).click();
  await page.mouse.click(200, 760);
  assert.equal(await menu.isVisible(), false);
  await ctx.close();
});

await test("the top bar stays on one line on a small tablet", async () => {
  const ctx = await browser.newContext({ viewport: { width: 740, height: 900 } });
  const page = await ctx.newPage();
  await page.goto(base + "/models/");
  const bar = await page.locator("#menu").evaluate((el) => ({ height: el.querySelector("ul").offsetHeight, right: document.querySelector(".nav-end").getBoundingClientRect().right }));
  assert.ok(bar.height < 50, `the links wrap: ${bar.height}px high`);
  assert.ok(bar.right <= 740, `the bar ends at ${bar.right}px`);
  await ctx.close();
});

await test("the top bar has no Install link, only the Get started button", async () => {
  const ctx = await browser.newContext({ viewport: viewports.desktop });
  const page = await ctx.newPage();
  await page.goto(base + "/");
  assert.equal(await page.locator("#menu ul a", { hasText: "Install" }).count(), 0);
  assert.equal(await page.locator("#menu a.btn", { hasText: "Get started" }).getAttribute("href"), "/install/");
  await ctx.close();
});

await test("the box under the pointer glows blue and follows it", async () => {
  const ctx = await browser.newContext({ viewport: viewports.desktop });
  const page = await ctx.newPage();
  await page.goto(base + "/product/");
  const card = page.locator(".card").first();
  await card.scrollIntoViewIfNeeded();
  await page.waitForTimeout(1200);
  const box = await card.boundingBox();
  await page.mouse.move(box.x + 40, box.y + 40);
  await page.mouse.move(box.x + 60, box.y + 50);
  await page.waitForTimeout(500);
  const glow = await card.evaluate((el) => ({ shadow: getComputedStyle(el).boxShadow, spot: getComputedStyle(el, "::after").opacity, mx: el.style.getPropertyValue("--mx") }));
  assert.match(glow.shadow, /22, 104, 236/, "no blue glow: " + glow.shadow);
  assert.equal(glow.spot, "1");
  assert.ok(glow.mx.endsWith("px"), "the spotlight doesn't follow the pointer");
  await ctx.close();
});

await test("the numbers count up and the terminal prints itself", async () => {
  const ctx = await browser.newContext({ viewport: viewports.desktop });
  const page = await ctx.newPage();
  await page.goto(base + "/");
  const first = page.locator(".stat .big span").first();
  await first.scrollIntoViewIfNeeded();
  await page.waitForTimeout(2200);
  assert.equal((await first.textContent()).trim(), "1,048,576", "the figure doesn't end on its real value");
  await page.locator(".terminal").first().scrollIntoViewIfNeeded();
  await page.waitForTimeout(500);
  assert.equal(await page.locator(".terminal.go").count(), 1, "the terminal never started printing");
  await ctx.close();
});

await test("the stat boxes keep their size while the numbers count", async () => {
  const ctx = await browser.newContext({ viewport: viewports.desktop });
  const page = await ctx.newPage();
  await page.goto(base + "/");
  const cards = page.locator(".stat");
  await cards.first().scrollIntoViewIfNeeded();
  const sizes = new Set();
  for (let i = 0; i < 14; i++) {
    const boxes = await cards.evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return `${Math.round(r.width)}x${Math.round(r.height)}`; }));
    sizes.add(boxes.join(","));
    await page.waitForTimeout(150);
  }
  assert.equal(sizes.size, 1, "the boxes changed size while counting: " + [...sizes].join(" | "));
  await ctx.close();
});

await test("the five modes light up in turn and the default one stays lit", async () => {
  const ctx = await browser.newContext({ viewport: viewports.desktop });
  const page = await ctx.newPage();
  await page.goto(base + "/product/");
  await page.locator("[data-tour]").scrollIntoViewIfNeeded();
  const seen = new Set();
  for (let i = 0; i < 40; i++) {
    const lit = await page.locator("[data-tour] > .card.lit .kicker").allTextContents();
    assert.ok(lit.length <= 1, "more than one card is lit");
    lit.forEach((t) => seen.add(t.trim().split(" ")[0]));
    await page.waitForTimeout(200);
  }
  assert.deepEqual([...seen].sort(), ["Frontier", "Hybrid", "Scale", "Solo", "Team"]);
  assert.match((await page.locator("[data-tour] > .card.lit .kicker").allTextContents()).join(), /Solo/, "the default doesn't stay lit");
  await ctx.close();
});

await test("the fallback section explains the handover and shows the notification", async () => {
	const ctx = await browser.newContext({ viewport: viewports.desktop });
	const page = await ctx.newPage();
	await page.goto(base + "/how-it-works/");
	const section = page.locator("#fallback");
	assert.equal(await section.count(), 1);
	await section.scrollIntoViewIfNeeded();
	assert.equal(
		(await section.locator(".notification:not(.reclaim) p").textContent()).trim(),
		"GPU model is ready; new requests now use the GPU instead of the fallback.",
	);
	assert.equal(
		(await section.locator(".notification.reclaim p").textContent()).trim(),
		"AWS reclaimed the GPU; new requests now use the fallback through Amazon Bedrock until the replacement is ready.",
	);
	assert.match(await section.locator(".notification:not(.reclaim) .demo-tag").textContent(), /Illustrative/);
	const logo = section.locator(".notification:not(.reclaim) .notification-icon img");
	assert.equal(await logo.getAttribute("src"), "/assets/logo.svg");
	assert.equal(await logo.evaluate((i) => i.complete && i.naturalWidth > 0), true);
	assert.match(await section.locator("figcaption").textContent(), /illustrative macOS notifications/i);
	const img = section.locator('img[src="/assets/opencode-handover.webp"]');
	assert.equal(await img.getAttribute("loading"), "lazy");
	await page.waitForFunction(() => {
		const i = document.querySelector("#fallback img[src='/assets/opencode-handover.webp']");
		return i && i.complete && i.naturalWidth === 2638 && i.naturalHeight === 1180;
	});
	assert.ok((await img.getAttribute("alt")).length > 60, "the screenshot needs useful alt text");

	const boxes = await section.locator(".notification").evaluateAll((els) => els.map((el) => {
		const r = el.getBoundingClientRect();
		return { top: r.top, bottom: r.bottom };
	}));
	assert.equal(boxes.length, 2);
	assert.ok(boxes[1].top >= boxes[0].bottom, `the notifications overlap: ${JSON.stringify(boxes)}`);

	// The same spotlight and lift as the cards.
	const shot = section.locator(".desktop-shot");
	await shot.hover({ position: { x: 60, y: 60 } });
	// The end of the transition, however slow the machine.
	await shot.evaluate((el) => Promise.all(el.getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
	await page.waitForFunction((el) => getComputedStyle(el, "::after").opacity === "1", await shot.elementHandle());
	const hover = await shot.evaluate((el) => ({
		shadow: getComputedStyle(el).boxShadow,
		spot: getComputedStyle(el, "::after").opacity,
		mx: el.style.getPropertyValue("--mx"),
		translate: getComputedStyle(el).translate,
	}));
	assert.match(hover.shadow, /22, 104, 236/, "no blue glow: " + hover.shadow);
	assert.equal(hover.spot, "1");
	assert.ok(hover.mx.endsWith("px"), "the spotlight doesn't follow the pointer");
	assert.match(hover.translate, /-4px/, "no lift: " + hover.translate);
	await ctx.close();
});

await test("a command block has a Copy button that copies the commands", async () => {
  const ctx = await browser.newContext({ viewport: viewports.desktop, permissions: ["clipboard-read", "clipboard-write"] });
  const page = await ctx.newPage();
  await page.goto(base + "/install/");
  await page.locator("#quickstart").scrollIntoViewIfNeeded();
  await page.getByRole("button", { name: "Copy the commands" }).first().click();
  const copied = await page.evaluate(() => navigator.clipboard.readText());
  assert.match(copied, /^brew install momoelbn\/tap\/vramless\nvramless init\nvramless up$/);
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
