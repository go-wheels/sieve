import assert from "node:assert/strict";
import { createInterface } from "node:readline";
import { setTimeout as delay } from "node:timers/promises";
import { chromium } from "playwright";

const origin = new URL(process.argv[2]);
assert.equal(origin.hostname, "127.0.0.1");
const fixtures = new Map();
const input = createInterface({ input: process.stdin });
input.on("line", line => {
  const { sample, x } = JSON.parse(line);
  fixtures.set(sample, x);
});

const compactJWE = /^[\w-]+\.[\w-]*\.[\w-]+\.[\w-]+\.[\w-]+$/;

async function replaceLifetime(route, value) {
  const response = await route.fetch();
  const headers = response.headers();
  if (value === null) delete headers["x-sieve-expires-in-ms"];
  else headers["x-sieve-expires-in-ms"] = value;
  await route.fulfill({response, headers});
}

async function assertChallenge(response) {
  const request = response.request();
  assert.equal(request.headers()["content-type"], "application/json");
  assert.deepEqual(request.postDataJSON(), { action: "login" });
  assert.equal(response.headers()["content-type"], "application/json");
  assert.equal(response.headers()["x-sieve-expires-in-ms"], "90000");
  const puzzle = await response.json();
  assert.match(puzzle.background, /^data:image\/png;base64,/);
  assert.ok(puzzle.width > 0 && puzzle.height > 0);
  return puzzle.id;
}

const browser = await chromium.launch();
try {
  for (const sample of [
    { name: "HTML / mouse, 125% layout zoom", path: "/", mode: "mouse", width: 900 },
    { name: "React / keyboard", path: "/react.html", mode: "keyboard", width: 640 },
    { name: "React / mobile touch, narrow layout and 2x DPR", path: "/react.html", mode: "touch", width: 310 },
    { name: "React / expired token clears form", path: "/react.html", mode: "keyboard", width: 640, expireToken: true },
    { name: "HTML / missing token lifetime disables login", path: "/", mode: "mouse", width: 900, omitTokenLifetime: true },
  ]) {
    const touch = sample.mode === "touch";
    const context = await browser.newContext({
      extraHTTPHeaders: { "X-Test-Sample": sample.mode },
      viewport: { width: sample.width, height: 670 }, hasTouch: touch, isMobile: touch, deviceScaleFactor: touch ? 2 : 1,
    });
    const page = await context.newPage();
    if (sample.expireToken) await page.clock.install();
    if (sample.omitTokenLifetime) await page.route("**/verify", route => replaceLifetime(route, null));
    const errors = [];
    page.on("pageerror", err => errors.push(err.message));
    const issued = page.waitForResponse(r => r.url().endsWith("/challenge"));
    await page.goto(new URL(sample.path, origin).href);
    const puzzleId = await assertChallenge(await issued);
    if (sample.mode === "mouse") await page.addStyleTag({content: "html {zoom: 1.25}"});
    const thumb = page.getByRole("slider");
    await page.locator(".sieve-land").waitFor();
    const originalThumb = await thumb.elementHandle();
    const maxX = Number(await thumb.getAttribute("aria-valuemax"));
    const target = fixtures.get(sample.mode);
    assert.ok(Number.isFinite(target), "missing test fixture");
    const verification = page.waitForResponse(r => r.url().endsWith("/verify"));
    if (sample.mode === "keyboard") {
      await thumb.focus();
      let offset = 0;
      while (offset + 10 <= target) {
        await thumb.press("Shift+ArrowRight"); offset += 10;
        await delay(48);
      }
      while (offset + 2 <= target) {
        await thumb.press("ArrowRight"); offset += 2;
        await delay(90);
      }
      await delay(230);
      await thumb.press("Enter");
    } else {
      const rail = await page.locator(".sieve-rail").boundingBox();
      const handle = await thumb.boundingBox();
      const x = handle.x + handle.width / 2, y = handle.y + handle.height / 2;
      const travel = (rail.width - handle.width) / maxX;
      const cdp = touch ? await context.newCDPSession(page) : null;
      const event = async (type, dx, dy) => {
        if (cdp) {
          await cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: x + dx, y: y + dy }] });
        } else {
          await page.mouse.move(x + dx, y + dy);
          if (type === "touchStart") await page.mouse.down();
          if (type === "touchEnd") await page.mouse.up();
        }
      };
      await event("touchStart", 0, 0);
      // Fixed UI exercise including a pause and a small backward correction.
      for (const [fraction, dy, ms] of [[.16, 1, 95], [.42, 2, 110], [.76, 0, 140], [.95, -1, 190], [1.02, 1, 110], [1, 0, 110]]) {
        await delay(ms);
        await event("touchMove", target * travel * fraction, dy);
      }
      await delay(70);
      await event("touchEnd", target * travel, 0);
    }
    const verified = await verification;
    assert.equal(verified.status(), 200, sample.name);
    const submit = page.getByRole("button", { name: "模拟登录" });
    if (sample.omitTokenLifetime) {
      assert.equal(verified.headers()["x-sieve-expires-in-ms"], undefined);
      await page.getByText("暂时无法完成验证，请换一张再试", {exact: true}).waitFor();
      assert.ok(await submit.isDisabled());
      assert.deepEqual(errors, []);
      console.log("PASS", sample.name);
      await context.close();
      continue;
    }
    assert.equal(verified.headers()["x-sieve-expires-in-ms"], "10000");
    const answer = verified.request().postDataJSON();
    assert.deepEqual(Object.keys(answer).sort(), ["id", "proof"]);
    assert.equal(answer.id, puzzleId);
    assert.match(answer.proof, compactJWE);
    assert.match((await verified.json()).token, compactJWE);
    await page.getByText("验证通过", { exact: true }).waitFor();
    assert.ok(await page.getByText("向右拖动滑块", { exact: true }).isHidden());
    assert.ok(await submit.isEnabled());
    const nextPuzzle = page.waitForResponse(r => r.url().endsWith("/challenge"));
    if (sample.expireToken) {
      await page.clock.fastForward(10_001);
      assert.notEqual(await assertChallenge(await nextPuzzle), puzzleId);
      await page.getByText("将拼块对准图中的缺口", {exact: true}).waitFor();
      assert.ok(await submit.isDisabled());
      assert.ok(await originalThumb.evaluate(el => el.isConnected));
      assert.deepEqual(errors, []);
      console.log("PASS", sample.name);
      await context.close();
      continue;
    }
    const submitted = page.waitForResponse(r => r.url().endsWith("/login"));
    await submit.click();
    await page.getByText("模拟登录成功", { exact: true }).waitFor();
    const login = await submitted;
    const headers = login.request().headers();
    assert.match(headers["x-sieve-token"], compactJWE);
    assert.deepEqual(login.request().postDataJSON(), { rememberMe: false });
    assert.deepEqual(await login.json(), { accepted: true });
    assert.notEqual(await assertChallenge(await nextPuzzle), puzzleId);
    assert.ok(await originalThumb.evaluate(el => el.isConnected));
    const replay = await context.request.post(login.url(), {
      headers: { "Content-Type": "application/json", "X-Sieve-Token": headers["x-sieve-token"] },
      data: login.request().postData(),
    });
    assert.equal(replay.status(), 403);
    assert.deepEqual(errors, []);
    console.log("PASS", sample.name);
    await context.close();
  }

  // Hold the old request while the widget refreshes; only the new puzzle may appear.
  const page = await browser.newPage();
  await page.clock.install();
  let release;
  const hold = new Promise(resolve => { release = resolve; });
  let requests = 0;
  await page.route("**/challenge", async route => {
    const old = ++requests === 1;
    const response = await route.fetch();
    if (old) await hold;
    await route.fulfill({response}).catch(() => {});
  });
  const firstRequest = page.waitForRequest(r => r.url().endsWith("/challenge"));
  await page.goto(origin.href);
  await firstRequest;
  const newRequest = page.waitForResponse(r => r.url().endsWith("/challenge"));
  await page.getByRole("button", {name: "换一张"}).click();
  await assertChallenge(await newRequest);
  const scene = page.locator(".sieve-land");
  await scene.waitFor();
  const freshImage = await scene.getAttribute("src");
  release();
  await delay(100);
  assert.equal(await scene.getAttribute("src"), freshImage);
  console.log("PASS refresh ignores stale challenge");
  await page.clock.fastForward(90_001);
  await page.getByText("拼图已过期，请换一张", {exact: true}).waitFor();
  assert.ok(await page.getByRole("slider").isDisabled());
  assert.equal(requests, 2);
  await page.getByRole("button", {name: "换一张"}).click();
  await page.getByText("将拼块对准图中的缺口", {exact: true}).waitFor();
  assert.ok(await page.getByRole("slider").isEnabled());
  console.log("PASS idle challenge expires locally and can be refreshed");
  await page.route("**/challenge", route => route.abort("failed"));
  await page.getByRole("button", {name: "换一张"}).click();
  await page.getByRole("status").filter({hasText: "拼图加载失败，请点「换一张」重试"}).waitFor();
  console.log("PASS failed fetch shows how to reload the puzzle");
  for (const lifetime of [null, "0", "1e3"]) {
    const invalid = await browser.newPage();
    await invalid.route("**/challenge", route => replaceLifetime(route, lifetime));
    await invalid.goto(new URL("/react.html", origin).href);
    await invalid.getByText("拼图加载失败，请点「换一张」重试", {exact: true}).waitFor();
    assert.ok(await invalid.getByRole("slider").isDisabled());
    await invalid.close();
  }
  console.log("PASS missing or invalid challenge lifetime disables the slider");
} finally {
  await browser.close();
  input.close();
  process.stdin.unref();
}

