import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { chromium } from "playwright";
import { isRingLink, updateVerification, checkSite, visibleLinks, verificationLifetime } from "./verify-links.mjs";

test("only actual webring links qualify", () => {
  for (const link of [
    "https://ring.seggs.lol/", "https://ring.seggs.lol/random",
    "https://ring.seggs.lol/redirect?from=member&dir=prev",
    "https://ring.seggs.lol/redirect?dir=next&from=member",
  ]) assert.equal(isRingLink(link, "member"), true, link);
  for (const link of [
    "https://threadlocked.xyz/", "https://www.threadlocked.xyz/#join",
    "https://threadlocked.xyz/blogroll/", "https://ring.seggs.lol/webring",
    "https://threadlocked.xyz.example/", "https://threadlocked.xyz@evil.example/",
    "https://example.com/?next=https://threadlocked.xyz", "javascript:alert('threadlocked.xyz')",
    "https://ring.seggs.lol/redirect?from=someone-else&dir=next",
    "https://ring.seggs.lol/redirect?from=member&dir=wrong", "not a url",
  ]) assert.equal(isRingLink(link, "member"), false, link);
});

test("confirmed removal clears verification; errors cannot create or extend verification", () => {
  const entry = { name: "member", url: "https://member.example/" };
  const now = new Date("2026-12-16T00:00:00Z");
  const verified = updateVerification(entry, { status: "verified", link: "https://ring.seggs.lol/" }, {}, now);
  assert.equal(Date.parse(verified.valid_until), now.getTime() + verificationLifetime);
  const later = new Date(now.getTime() + 3600000);
  const outage = updateVerification(entry, { status: "unreachable" }, verified, later);
  assert.equal(outage.valid_until, verified.valid_until);
  const oldCommunityLink = { ...verified, link: "https://threadlocked.xyz/" };
  assert.equal(updateVerification(entry, { status: "unreachable" }, oldCommunityLink, later).valid_until, undefined);
  const removed = updateVerification(entry, { status: "missing" }, verified, later);
  assert.equal(removed.valid_until, undefined);
  assert.equal(updateVerification(entry, { status: "unreachable" }, removed, later).valid_until, undefined);
  assert.equal(updateVerification(entry, { status: "unreachable" }, {}, later).valid_until, undefined);
  assert.equal(updateVerification({ ...entry, url: "https://new.example/" }, { status: "unreachable" }, verified, later).valid_until, undefined);
  assert.equal(updateVerification(entry, { status: "unreachable" }, verified, new Date(now.getTime() + verificationLifetime + 1)).valid_until, undefined);
  assert.ok(updateVerification(entry, { status: "verified", link: "https://ring.seggs.lol/" }, removed, later).valid_until);
});

test("rendered homepage links count; hidden links and code examples do not", async t => {
  const browser = await chromium.launch();
  t.after(() => browser.close());
  const page = await browser.newPage();
  await page.setContent(`
    <!-- <a href="https://threadlocked.xyz/">Comment</a> -->
    <pre><a href="https://threadlocked.xyz/">Code sample</a></pre>
    <a hidden href="https://threadlocked.xyz/">Hidden</a>
    <div style="opacity:0"><a href="https://threadlocked.xyz/">Transparent</a></div>
    <a style="display:none" href="https://threadlocked.xyz/">CSS hidden</a>
    <a href="https://threadlocked.xyz/"><svg width="88" height="31"><rect width="88" height="31"/></svg></a>
  `);
  assert.deepEqual(await visibleLinks(page), ["https://threadlocked.xyz/"]);
  await page.close();

  const server = createServer((req, res) => {
    if (req.url === "/error") { res.writeHead(503); res.end("Unavailable"); return; }
    if (req.url === "/plain") { res.end("Not a webpage"); return; }
    res.setHeader("Content-Type", "text/html");
    if (req.url === "/challenge") { res.end("<title>Just a moment...</title><h1>Verify your browser</h1>"); return; }
    if (req.url === "/community-only") { res.end('<p>I help run <a href="https://threadlocked.xyz/">Threadlocked</a>.</p>'); return; }
    res.end(req.url === "/dynamic" ? `<script>setTimeout(()=>{document.body.innerHTML='<a href="https://ring.seggs.lol/">Threadlocked webring</a>'},25)</script>` : "<h1>A site without the link</h1>");
  });
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise(resolve => server.close(resolve)));
  const origin = `http://127.0.0.1:${server.address().port}`;
  const options = { settleMs: 75, timeoutMs: 3000 };
  assert.equal((await checkSite(browser, { name: "member", url: origin + "/dynamic" }, options)).status, "verified");
  assert.equal((await checkSite(browser, { name: "member", url: origin + "/missing" }, options)).status, "missing");
  assert.equal((await checkSite(browser, { name: "member", url: origin + "/community-only" }, options)).status, "missing");
  for (const path of ["/error", "/plain", "/challenge"]) {
    assert.equal((await checkSite(browser, { name: "member", url: origin + path }, options)).status, "unreachable", path);
  }
});
