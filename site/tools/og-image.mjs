// Renders assets/og-image.png (the link preview) from og-image.html. Run it after changing the card.
//   node tools/og-image.mjs        (CHROME=1 uses the installed Chrome)
import { chromium } from "playwright";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const browser = await chromium.launch(process.env.CHROME ? { channel: "chrome" } : {});
const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
await page.goto("file://" + join(here, "og-image.html"));
await page.screenshot({ path: join(here, "..", "assets", "og-image.png") });
await browser.close();
console.log("wrote assets/og-image.png");
