import fs from 'node:fs';
import path from 'node:path';
import url from 'node:url';
import crypto from 'node:crypto';
import { startSiteServer } from './server.mjs';
import { launchBrowser, attachMonitor, assertCleanMonitor, assert, assertEqual, waitForCleanImages } from './helpers.mjs';

const __dirname = path.dirname(url.fileURLToPath(import.meta.url));
const rootDir = process.env.STATIV_ROOT || path.resolve(__dirname, '..', '..');
const siteDir = process.env.STATIV_SITE || path.join(rootDir, '_build', 'demo', 'site');
const outDir = process.env.STATIV_SCREENSHOT_DIR || path.join(rootDir, 'docs', 'screenshots');
if (!fs.existsSync(path.join(siteDir, 'index.html'))) {
  console.error(`Missing demo site at ${siteDir}; run scripts/browser-site.sh first.`);
  process.exit(2);
}
fs.mkdirSync(outDir, { recursive: true });

const background = { light: 'rgb(251, 250, 248)', dark: 'rgb(17, 16, 16)' };
const srv = await startSiteServer(siteDir, '/');
const browser = await launchBrowser();

async function waitStable(page) {
  await page.waitForLoadState('domcontentloaded');
  await waitForCleanImages(page);
  await page.evaluate(async () => {
    if (document.fonts && document.fonts.ready) await document.fonts.ready;
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  });
  await page.waitForTimeout(120);
}

async function captureTheme(theme) {
  const context = await browser.newContext({
    viewport: { width: 1440, height: 1000 },
    colorScheme: theme === 'dark' ? 'dark' : 'light',
  });
  // Explicit theme preference before navigation/page scripts.
  await context.addInitScript((pref) => {
    try { localStorage.setItem('stativ-theme', pref); } catch (e) {}
  }, theme);
  const page = await context.newPage();
  const monitor = attachMonitor(page, srv.origin, '/');
  const verifyTheme = async (where) => {
    await page.waitForFunction((want) => document.documentElement.getAttribute('data-theme') === want, theme);
    const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
    assertEqual(bg, background[theme], `${where} ${theme} computed background`);
    const pref = await page.evaluate(() => localStorage.getItem('stativ-theme'));
    assertEqual(pref, theme, `${where} stored theme preference`);
  };
  const shot = async (name, viewport) => {
    if (viewport) await page.setViewportSize(viewport);
    await waitStable(page);
    await verifyTheme(name);
    const file = path.join(outDir, `${name}-${theme}.png`);
    await page.screenshot({ path: file, fullPage: false });
    return file;
  };

  // Homepage
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(srv.baseURL);
  await verifyTheme('home');
  await shot('home', { width: 1440, height: 1000 });

  // Repository overview
  await page.setViewportSize({ width: 1440, height: 1100 });
  await page.goto(srv.baseURL + 'atlas/');
  await verifyTheme('repo');
  await shot('repo', { width: 1440, height: 1100 });

  // Source file with a selected line
  await page.goto(srv.baseURL + 'atlas/blob/main/src/main.go/#L3');
  await page.waitForFunction(() => document.querySelectorAll('[data-code] .line.selected').length === 1);
  await verifyTheme('source');
  await shot('source', { width: 1440, height: 900 });

  // Commit diff page (find the deterministic commit via the real paginated log)
  await page.goto(srv.baseURL + 'atlas/log/');
  await waitStable(page);
  let commitHref = null;
  for (let i = 0; i < 10 && !commitHref; i++) {
    const commitLink = page.locator('.commits a', { hasText: 'Add Rust parser and changelog' }).first();
    if (await commitLink.count()) {
      commitHref = await commitLink.getAttribute('href');
      break;
    }
    const next = page.locator('a[rel="next"]');
    if (!(await next.count())) break;
    await next.click();
    await page.waitForLoadState();
  }
  if (!commitHref) throw new Error('diff demo commit not found in log');
  await page.goto(srv.origin + commitHref);
  await page.waitForSelector('.diff');
  await verifyTheme('diff');
  await shot('diff', { width: 1440, height: 1100 });

  // Commit history page
  await page.goto(srv.baseURL + 'atlas/log/');
  await verifyTheme('commits');
  await shot('commits', { width: 1440, height: 900 });

  // Tags page
  await page.goto(srv.baseURL + 'atlas/tags/');
  await verifyTheme('tags');
  await shot('tags', { width: 1440, height: 900 });

  // Real file finder loading the real generated files.json
  await page.goto(srv.baseURL + 'atlas/');
  await waitStable(page);
  const responsePromise = page.waitForResponse((r) => r.url().endsWith('/atlas/files.json') && r.status() === 200);
  await page.locator('[data-finder-open]').click();
  await responsePromise;
  await page.waitForFunction(() => {
    const s = document.querySelector('[data-finder-status]');
    return s && /paths indexed/.test(s.textContent || '');
  });
  await page.locator('#finder-input').fill('main');
  await page.waitForFunction(() => {
    const links = Array.from(document.querySelectorAll('[data-finder-results] a'));
    return links.some((a) => a.textContent.includes('src/main.go'));
  });
  await verifyTheme('finder');
  await shot('finder', { width: 1440, height: 900 });

  // Mobile layout
  await page.keyboard.press('Escape');
  await page.goto(srv.baseURL + 'atlas/');
  await verifyTheme('mobile');
  await shot('mobile', { width: 390, height: 844 });

  await context.close();
  assertCleanMonitor(monitor, `screenshots ${theme}`);
}

for (const theme of ['light', 'dark']) {
  await captureTheme(theme);
}

await browser.close();
await srv.close();

// Verify every light/dark pair differs and no stale screenshot names remain.
const files = fs.readdirSync(outDir).filter((f) => f.endsWith('.png'));
const pairs = new Set(files.map((f) => f.replace(/-(light|dark)\.png$/, '')));
const sha = (f) => crypto.createHash('sha256').update(fs.readFileSync(path.join(outDir, f))).digest('hex');
for (const name of pairs) {
  const l = path.join(outDir, `${name}-light.png`);
  const d = path.join(outDir, `${name}-dark.png`);
  if (!fs.existsSync(l) || !fs.existsSync(d)) {
    throw new Error(`missing light/dark pair for ${name}`);
  }
  if (sha(`${name}-light.png`) === sha(`${name}-dark.png`)) {
    throw new Error(`light and dark screenshots are byte-identical for ${name}`);
  }
}
console.log(`captured ${files.length} screenshots into ${outDir}; all light/dark pairs differ`);
