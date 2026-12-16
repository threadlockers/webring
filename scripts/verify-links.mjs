import { readFile, writeFile, rename, appendFile } from "node:fs/promises";
import { fileURLToPath, pathToFileURL } from "node:url";
import { chromium } from "playwright";

const root = new URL("../", import.meta.url);
export const verificationLifetime = 72 * 60 * 60 * 1000;

export function isRingLink(href, name) {
  let url;
  try { url = new URL(href); } catch { return false; }
  if (!["http:", "https:"].includes(url.protocol) || url.username || url.password || url.port) return false;
  const host = url.hostname.toLowerCase().replace(/^www\./, "");
  if (host !== "ring.seggs.lol") return false;
  if (url.pathname === "/" || url.pathname === "/random") return true;
  return url.pathname === "/redirect" && url.searchParams.get("from") === name &&
    ["prev", "next"].includes(url.searchParams.get("dir"));
}

export function updateVerification(entry, result, previous, now = new Date()) {
  const sameSite = previous?.url === entry.url;
  const record = { url: entry.url, status: result.status, checked_at: now.toISOString() };
  if (sameSite && previous.last_verified_at) record.last_verified_at = previous.last_verified_at;
  if (result.status === "verified") {
    record.last_verified_at = now.toISOString();
    record.valid_until = new Date(now.getTime() + verificationLifetime).toISOString();
    record.link = result.link;
  } else if (result.status === "unreachable" && sameSite &&
             ["verified", "unreachable"].includes(previous.status) &&
             isRingLink(previous.link, entry.name) &&
             Date.parse(previous.valid_until) > now.getTime()) {
    record.valid_until = previous.valid_until;
    record.link = previous.link;
  }
  if (result.detail) record.detail = result.detail;
  return record;
}

// Inspect the rendered page: source comments, hidden links, and code samples do not count.
export async function visibleLinks(page) {
  return page.locator("a[href]").evaluateAll(anchors => anchors.filter(anchor => {
    if (anchor.closest("pre, code, template, [inert]")) return false;
    if (!anchor.textContent.trim() && !anchor.querySelector("img, svg, canvas")) return false;
    const rect = anchor.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return false;
    for (let el = anchor; el; el = el.parentElement) {
      const style = getComputedStyle(el);
      if (style.display === "none" || style.visibility !== "visible" ||
          Number(style.opacity) === 0 || el.hidden || el.getAttribute("aria-hidden") === "true") return false;
    }
    return true;
  }).map(anchor => anchor.href));
}

export async function checkSite(browser, entry, { settleMs = 2500, timeoutMs = 20000 } = {}) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, serviceWorkers: "block" });
  try {
    const page = await context.newPage();
    const response = await page.goto(entry.url, { waitUntil: "domcontentloaded", timeout: timeoutMs });
    if (!response?.ok()) return { status: "unreachable", detail: `HTTP ${response?.status() ?? "no response"}` };
    if (!(response.headers()["content-type"] ?? "").toLowerCase().includes("text/html")) {
      return { status: "unreachable", detail: "Homepage did not return HTML." };
    }
    const expectedHost = new URL(entry.url).hostname.replace(/^www\./, "");
    if (new URL(page.url()).hostname.replace(/^www\./, "") !== expectedHost) {
      return { status: "unreachable", detail: "Homepage redirects to a different domain; update its directory URL." };
    }
    await page.waitForTimeout(settleMs);
    let links = await visibleLinks(page);
    // Footer widgets may be added lazily as the page scrolls.
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await page.waitForTimeout(settleMs);
    if (new URL(page.url()).hostname.replace(/^www\./, "") !== expectedHost) {
      return { status: "unreachable", detail: "Homepage redirects to a different domain; update its directory URL." };
    }
    const challenged = await page.evaluate(() =>
      /^(just a moment|attention required|access denied|verify you are human|vercel security checkpoint)/i.test(document.title) ||
      Boolean(document.querySelector('#challenge-running, #challenge-form, #cf-challenge-running, [data-testid="challenge-page"]'))
    );
    if (challenged) return { status: "unreachable", detail: "Homepage returned a browser verification challenge." };
    links = [...links, ...await visibleLinks(page)];
    const link = links.find(href => isRingLink(href, entry.name));
    return link ? { status: "verified", link } : { status: "missing", detail: "No visible webring link on the homepage." };
  } catch (error) {
    return { status: "unreachable", detail: error.message.split("\n")[0].slice(0, 240) };
  } finally {
    await context.close();
  }
}

async function main() {
  const entries = JSON.parse(await readFile(new URL("webring.json", root), "utf8"));
  const previous = JSON.parse(await readFile(new URL("verification.json", root), "utf8"));
  const now = new Date();
  const browser = await chromium.launch();
  const records = new Map();
  let cursor = 0;
  try {
    await Promise.all(Array.from({ length: Math.min(4, entries.length) }, async () => {
      while (cursor < entries.length) {
        const entry = entries[cursor++];
        let result = await checkSite(browser, entry);
        // Confirm a missing link in a fresh browser context before clearing verification.
        if (result.status !== "verified") {
          const retry = await checkSite(browser, entry);
          result = retry.status === "verified" || result.status === retry.status
            ? retry : { status: "unreachable", detail: "Homepage checks disagreed; retry on the next run." };
        }
        records.set(entry.name, updateVerification(entry, result, previous.sites?.[entry.name], now));
        console.log(`${entry.name}: ${result.status}${result.link ? " " + result.link : ""}`);
      }
    }));
  } finally {
    await browser.close();
  }
  const snapshot = { checked_at: now.toISOString(), sites: Object.fromEntries(entries.map(e => [e.name, records.get(e.name)])) };
  const path = fileURLToPath(new URL("verification.json", root));
  await writeFile(path + ".tmp", JSON.stringify(snapshot, null, 2) + "\n");
  await rename(path + ".tmp", path);
  const verified = [...records.values()].filter(r => Date.parse(r.valid_until) > now.getTime()).length;
  const summary = `${verified} of ${entries.length} sites have a verified webring link and are eligible for the APIs and navigation. All ${entries.length} sites remain in the directory.`;
  console.log(summary);
  if (process.env.GITHUB_STEP_SUMMARY) {
    await appendFile(process.env.GITHUB_STEP_SUMMARY, summary + "\n\n" +
      entries.map(e => `- ${e.name}: ${records.get(e.name).status}`).join("\n") + "\n");
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch(error => { console.error(error); process.exitCode = 1; });
}
