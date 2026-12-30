import fs from 'node:fs';
import path from 'node:path';
import url from 'node:url';
import { startSiteServer } from './server.mjs';
import {
  launchBrowser,
  attachMonitor,
  assertCleanMonitor,
  assert,
  assertEqual,
  waitForCleanImages,
} from './helpers.mjs';
import AxeBuilder from '@axe-core/playwright';

const __dirname = path.dirname(url.fileURLToPath(import.meta.url));
const rootDir = process.env.STATIV_ROOT || path.resolve(__dirname, '..', '..');
const siteDir = process.env.STATIV_SITE || path.join(rootDir, '_build', 'demo', 'site');
const baseSiteDir = process.env.STATIV_BASE_SITE || path.join(rootDir, '_build', 'browser', 'site-base');

for (const [label, dir] of [['root site', siteDir], ['base site', baseSiteDir]]) {
  if (!fs.existsSync(path.join(dir, 'index.html'))) {
    console.error(`Missing ${label} at ${dir}; run scripts/browser-site.sh first.`);
    process.exit(2);
  }
}

const rootSrv = await startSiteServer(siteDir, '/');
const baseSrv = await startSiteServer(baseSiteDir, '/code/');
const browser = await launchBrowser();

const tests = [];
function test(name, fn) { tests.push({ name, fn }); }
const results = [];

async function withPage(contextOptions, fn, monitorOpts = {}) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, ...contextOptions });
  if (contextOptions.grantClipboard) {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: monitorOpts.origin || rootSrv.origin });
  }
  const page = await context.newPage();
  const monitor = attachMonitor(page, monitorOpts.origin || rootSrv.origin, monitorOpts.prefix || '/');
  try {
    await fn(page, context, monitor);
  } finally {
    await context.close();
  }
  return monitor;
}

test('homepage repository filtering and keyboard focus', async () => {
  let pendingMonitor;
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    await page.goto(rootSrv.baseURL);
    await waitForCleanImages(page);
    assertEqual(await page.locator('[data-repo-card]:not([hidden])').count(), 2, 'initial repository count');
    const filter = page.locator('[data-repo-filter]');
    assert(await filter.isVisible(), 'filter input should be revealed by JS');
    await filter.fill('notes');
    assertEqual(await page.locator('[data-repo-card]:not([hidden])').count(), 1, 'filtered count');
    assert((await page.locator('[data-filter-status]').textContent()).includes('1 of 2'), 'filter status');
    await filter.press('Escape');
    assertEqual(await page.locator('[data-repo-card]:not([hidden])').count(), 2, 'cleared filter count');
    await page.locator('.lede').click();
    await page.keyboard.press('/');
    const activeId = await page.evaluate(() => document.activeElement && document.activeElement.id);
    assertEqual(activeId, 'repo-filter', 'slash should focus repository filter');
  });
  assertCleanMonitor(pendingMonitor, 'homepage filter');
});

test('real file finder: real files.json, search, keyboard, navigation, escape, focus', async () => {
  let pendingMonitor;
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    await page.goto(rootSrv.baseURL + 'atlas/');
    await waitForCleanImages(page);
    const openBtn = page.locator('[data-finder-open]');
    assert(await openBtn.isVisible(), 'finder button visible');
    const responsePromise = page.waitForResponse((r) => r.url().endsWith('/atlas/files.json') && r.status() === 200);
    await openBtn.click();
    const response = await responsePromise;
    const files = await response.json();
    assert(Array.isArray(files) && files.length > 5, 'files.json should be a real non-empty index');
    const dialog = page.locator('[data-finder]');
    await page.waitForFunction(() => {
      const s = document.querySelector('[data-finder-status]');
      return s && /paths indexed/.test(s.textContent || '');
    });
    assert(await dialog.isVisible(), 'finder dialog visible');
    const input = page.locator('#finder-input');
    assertEqual(await page.evaluate(() => document.activeElement && document.activeElement.id), 'finder-input', 'finder input focused');
    await input.fill('main');
    await page.waitForFunction(() => {
      const res = document.querySelectorAll('[data-finder-results] a');
      return Array.from(res).some((a) => a.textContent.includes('src/main.go'));
    });
    assert((await page.locator('[data-finder-results]').textContent()).includes('src/main.go'), 'finder result');
    await input.press('ArrowDown');
    await input.press('ArrowUp');
    await input.press('Enter');
    await page.waitForURL(/\/atlas\/blob\/main\/src\/main\.go\/$/);
    assert((await page.locator('body').textContent()).includes('func main()'), 'navigated to main.go');
    // Escape closes and restores focus to the opener button.
    await page.goto(rootSrv.baseURL + 'atlas/');
    await page.waitForSelector('[data-finder-open]:visible');
    await page.locator('[data-finder-open]').click();
    await page.waitForSelector('[data-finder][open]');
    await page.keyboard.press('Escape');
    await page.waitForFunction(() => !document.querySelector('[data-finder]').hasAttribute('open'));
    const restored = await page.evaluate(() => document.activeElement && document.activeElement.hasAttribute('data-finder-open'));
    assert(restored, 'focus restored to finder opener');
    // Keyboard shortcut 'f' opens too.
    await page.locator('.page-title').click();
    await page.keyboard.press('f');
    await page.waitForSelector('[data-finder][open]');
    await page.keyboard.press('Escape');
  });
  assertCleanMonitor(pendingMonitor, 'file finder');
});

test('line permalinks, shift-click ranges, direct hash and copy actions', async () => {
  let pendingMonitor;
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: rootSrv.origin });
  const page = await context.newPage();
  const monitor = attachMonitor(page, rootSrv.origin);
  pendingMonitor = monitor;
  await page.goto(rootSrv.baseURL + 'atlas/blob/main/src/main.go/');
  await waitForCleanImages(page);
  await page.waitForSelector('[data-code] .line#L4');
  await page.locator('.line#L2 .ln').click();
  await page.waitForFunction(() => location.hash === '#L2');
  assertEqual(await page.locator('[data-code] .line.selected').count(), 1, 'single selected line');
  await page.locator('.line#L4 .ln').click({ modifiers: ['Shift'] });
  await page.waitForFunction(() => location.hash === '#L2-L4');
  assertEqual(await page.locator('[data-code] .line.selected').count(), 3, 'range selected lines');
  const selectedIds = await page.locator('[data-code] .line.selected').evaluateAll((els) => els.map((e) => e.id));
  assertEqual(selectedIds.join(','), 'L2,L3,L4', 'selected range ids');
  await page.locator('[data-copy-permalink]').click();
  await page.waitForFunction(() => document.querySelector('[data-copy-permalink]').textContent === 'Copied');
  const clip = await page.evaluate(() => navigator.clipboard.readText());
  assert(clip.endsWith('#L2-L4'), `clipboard permalink = ${clip}`);
  // Direct fragment navigation on load.
  await page.goto(rootSrv.baseURL + 'atlas/blob/main/src/main.go/#L3');
  await page.waitForFunction(() => document.querySelectorAll('[data-code] .line.selected').length === 1);
  assertEqual(await page.locator('[data-code] .line.selected').getAttribute('id'), 'L3', 'direct line hash');
  // Copy code and path.
  await page.locator('[data-copy-code]').click();
  await page.waitForFunction(() => document.querySelector('[data-copy-code]').textContent === 'Copied');
  const copiedCode = await page.evaluate(() => navigator.clipboard.readText());
  assert(copiedCode.startsWith('package main') && copiedCode.includes('func main()'), 'copied source code');
  await page.locator('[data-copy="src/main.go"]').click();
  await page.waitForFunction(() => document.querySelector('[data-copy="src/main.go"]').textContent === 'Copied');
  assertEqual(await page.evaluate(() => navigator.clipboard.readText()), 'src/main.go', 'copied file path');
  // Copy commit hash from the blob last-commit link target page.
  const commitHref = await page.locator('.blob-last a').first().getAttribute('href');
  assert(commitHref && commitHref.includes('/commit/'), 'last commit link present');
  await page.goto(rootSrv.origin + commitHref);
  const hashBtn = page.locator('.page-meta .copy-hash[data-copy]').first();
  await hashBtn.click();
  await page.waitForFunction(() => document.querySelector('.page-meta .copy-hash[data-copy]').textContent === 'Copied');
  const copiedHash = await page.evaluate(() => navigator.clipboard.readText());
  assert(/^[0-9a-f]{40}$/.test(copiedHash), `copied hash = ${copiedHash}`);
  // Copy clone URL from repository page.
  await page.goto(rootSrv.baseURL + 'atlas/');
  await page.locator('.clonebox .copy-btn').click();
  await page.waitForFunction(() => document.querySelector('.clonebox .copy-btn').textContent === 'Copied');
  assertEqual(await page.evaluate(() => navigator.clipboard.readText()), 'git clone https://example.com/git/atlas.git', 'clone URL clipboard');
  await context.close();
  assertCleanMonitor(monitor, 'line permalinks and copy');
});

test('clipboard failure feedback is accessible and truthful', async () => {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await context.addInitScript(() => {
    try {
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText: () => Promise.reject(new Error('clipboard denied')) },
      });
    } catch (e) {}
    document.execCommand = () => false;
  });
  const page = await context.newPage();
  const monitor = attachMonitor(page, rootSrv.origin);
  await page.goto(rootSrv.baseURL + 'atlas/');
  await page.locator('.clonebox .copy-btn').click();
  await page.waitForFunction(() => {
    const btn = document.querySelector('.clonebox .copy-btn');
    const live = document.querySelector('[data-live]');
    return btn && btn.textContent.includes('failed') && live && live.textContent.toLowerCase().includes('failed');
  });
  const btnText = await page.locator('.clonebox .copy-btn').textContent();
  assert(btnText.includes('failed') && btnText !== 'Copied', `failure button text = ${btnText}`);
  const live = await page.locator('[data-live]').textContent();
  assert(live.toLowerCase().includes('failed'), `failure live message = ${live}`);
  await context.close();
  assertCleanMonitor(monitor, 'clipboard failure');
});

test('theme switching, persistence, system preference and no-JS fallback markup', async () => {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, colorScheme: 'dark' });
  const page = await context.newPage();
  const monitor = attachMonitor(page, rootSrv.origin);
  await page.goto(rootSrv.baseURL);
  await page.waitForFunction(() => document.documentElement.getAttribute('data-theme') === 'dark');
  const bg = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  assertEqual(await bg(), 'rgb(17, 16, 16)', 'dark background');
  await page.emulateMedia({ colorScheme: 'light' });
  await page.waitForFunction(() => document.documentElement.getAttribute('data-theme') === 'light');
  assertEqual(await bg(), 'rgb(251, 250, 248)', 'light background');
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.waitForFunction(() => document.documentElement.getAttribute('data-theme') === 'dark');
  const toggle = page.locator('[data-theme-toggle]');
  assert(await toggle.isVisible(), 'theme toggle visible');
  await toggle.click(); // system -> light
  await page.waitForFunction(() => document.documentElement.getAttribute('data-theme') === 'light');
  assertEqual(await page.evaluate(() => localStorage.getItem('stativ-theme')), 'light', 'stored light preference');
  await toggle.click(); // light -> dark
  await page.waitForFunction(() => document.documentElement.getAttribute('data-theme') === 'dark');
  assertEqual(await page.evaluate(() => localStorage.getItem('stativ-theme')), 'dark', 'stored dark preference');
  await toggle.click(); // dark -> system
  await page.waitForFunction(() => localStorage.getItem('stativ-theme') === null);
  assertEqual(await page.evaluate(() => document.documentElement.getAttribute('data-theme')), 'dark', 'system resolves dark');
  // Persistence across reload.
  await page.evaluate(() => localStorage.setItem('stativ-theme', 'light'));
  await page.reload();
  await page.waitForFunction(() => document.documentElement.getAttribute('data-theme') === 'light');
  assertEqual(await bg(), 'rgb(251, 250, 248)', 'persisted light background');
  await toggle.click(); // light -> dark
  await page.reload();
  await page.waitForFunction(() => document.documentElement.getAttribute('data-theme') === 'dark');
  assertEqual(await bg(), 'rgb(17, 16, 16)', 'persisted dark background');
  // Theme boot script appears before stylesheets to avoid an initial flash.
  const head = await page.evaluate(() => document.head.innerHTML);
  assert(head.indexOf('/assets/theme.js') >= 0 && head.indexOf('/assets/theme.js') < head.indexOf('/assets/style.css'), 'theme boot before CSS');
  await context.close();
  assertCleanMonitor(monitor, 'theme');
});

test('markdown images, heading anchors, nested README and document navigation', async () => {
  let pendingMonitor;
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    await page.goto(rootSrv.baseURL + 'atlas/');
    await waitForCleanImages(page);
    const img = page.locator('.readme img').first();
    await img.waitFor();
    assert((await img.getAttribute('src')).includes('/atlas/raw/main/assets/mark.png'), 'README img resolves to raw');
    assert(await img.evaluate((el) => el.naturalWidth > 0), 'README image loaded');
    // README relative link to nested Markdown with heading fragment.
    await page.locator('.readme a', { hasText: 'guide' }).first().click();
    await page.waitForURL(/\/atlas\/blob\/main\/docs\/guide\.md\/(?:#.*)?$/);
    await page.waitForSelector('h2#getting-started');
    await page.locator('h2#getting-started .heading-anchor').click();
    await page.waitForFunction(() => location.hash === '#getting-started');
    // Directory page renders nested README and links to it.
    await page.goto(rootSrv.baseURL + 'atlas/tree/main/docs/');
    assert((await page.locator('.readme').textContent()).includes('Documentation'), 'directory README rendered');
    await page.locator('.readme-label a').click();
    await page.waitForURL(/\/atlas\/blob\/main\/docs\/README\.md\/$/);
    await page.waitForSelector('h1#documentation');
    assert((await page.locator('.markdown-document').textContent()).includes('This directory contains the guide and API notes'), 'nested README content');
  });
  assertCleanMonitor(pendingMonitor, 'markdown');
});

test('commit pagination, branch navigation, tags and archives', async () => {
  let pendingMonitor;
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    // Pagination: page 1 -> next -> final page has no next link.
    await page.goto(rootSrv.baseURL + 'atlas/log/');
    const indicator = page.locator('.page-indicator');
    assert((await indicator.textContent()).includes('Page 1 of'), 'log page 1 indicator');
    let safety = 0;
    while (await page.locator('a[rel="next"]').count()) {
      await page.locator('a[rel="next"]').click();
      await page.waitForLoadState();
      safety++;
      assert(safety < 10, 'pagination runaway');
    }
    assertEqual(await page.locator('a[rel="next"]').count(), 0, 'no next link on last page');
    assert(await page.locator('.page-link.disabled', { hasText: 'Next' }).count() >= 1, 'disabled next on final page');
    if (await page.locator('a[rel="prev"]').count()) {
      await page.locator('a[rel="prev"]').click();
      await page.waitForLoadState();
    }
    // Branch picker navigation.
    await page.goto(rootSrv.baseURL + 'atlas/');
    await page.locator('.ref-picker summary').click();
    const branchLink = page.locator('.ref-picker a', { hasText: 'feature/search' });
    assertEqual(await branchLink.count(), 1, 'generated branch link in picker');
    await branchLink.click();
    await page.waitForURL(/\/atlas\/tree\/feature%252Fsearch\/$/);
    assert((await page.locator('.page-meta').textContent()).includes('feature/search'), 'extra branch label');
    // Branches page and Browse files link.
    await page.goto(rootSrv.baseURL + 'atlas/branches/');
    const branchRow = page.locator('.refs-list li').filter({ has: page.locator('.ref-name', { hasText: /^feature\/search$/ }) });
    assertEqual(await branchRow.count(), 1, 'branch row');
    await branchRow.locator('a', { hasText: 'Browse files' }).click();
    await page.waitForURL(/\/atlas\/tree\/feature%252Fsearch\/$/);
    // Tags page, commit navigation and archive download.
    await page.goto(rootSrv.baseURL + 'atlas/tags/');
    const tagsText = await page.locator('.refs-list').textContent();
    assert(tagsText.includes('v0.1.0') && tagsText.includes('v0.2.0'), 'tag names listed');
    const archiveHref = await page.locator('.refs-list .ref-actions a').first().getAttribute('href');
    assert(archiveHref && archiveHref.endsWith('.zip'), 'tag archive link');
    const zipResp = await context.request.get(rootSrv.origin + archiveHref);
    assertEqual(zipResp.status(), 200, 'tag archive HTTP status');
    const zipBody = await zipResp.body();
    assert(zipBody.slice(0, 2).toString() === 'PK', 'tag archive is ZIP');
    const commitLink = page.locator('.refs-list a.hash').first();
    await commitLink.click();
    await page.waitForURL(/\/atlas\/commit\/[0-9a-f]{40}\/$/);
    assert(await page.locator('.diff').count() > 0 || (await page.locator('.empty-state').count()) > 0, 'commit page content');
    // Repository archive link.
    await page.goto(rootSrv.baseURL + 'atlas/');
    const repoZip = page.locator('a.btnzip');
    const repoZipHref = await repoZip.getAttribute('href');
    const repoZipResp = await context.request.get(rootSrv.origin + repoZipHref);
    assertEqual(repoZipResp.status(), 200, 'repo archive HTTP status');
    assert((await repoZipResp.body()).slice(0, 2).toString() === 'PK', 'repo archive ZIP');
  });
  assertCleanMonitor(pendingMonitor, 'navigation/tags/archives');
});

test('nested base URL deployment keeps links, assets and images under /code/', async () => {
  let pendingMonitor;
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    await page.goto(baseSrv.baseURL);
    await waitForCleanImages(page);
    const href = await page.locator('a.card').first().getAttribute('href');
    assert(href.startsWith('/code/'), `base card href = ${href}`);
    await page.locator('a.card').first().click();
    await page.waitForURL(/\/code\/atlas\/$/);
    await waitForCleanImages(page);
    const imgSrc = await page.locator('.readme img').first().getAttribute('src');
    assert(imgSrc.startsWith('/code/atlas/raw/main/'), `base image src = ${imgSrc}`);
    assert(await page.locator('.readme img').first().evaluate((el) => el.naturalWidth > 0), 'base image loaded');
    const styleHref = await page.locator('link[rel="stylesheet"]').first().getAttribute('href');
    assert(styleHref.startsWith('/code/assets/'), `base stylesheet href = ${styleHref}`);
    await page.locator('.readme a', { hasText: 'guide' }).first().click();
    await page.waitForURL(/\/code\/atlas\/blob\/main\/docs\/guide\.md\//);
    for (const p of monitor.requests) {
      assert(p.startsWith('/code/'), `request escaped base prefix: ${p}`);
    }
  }, { origin: baseSrv.origin, prefix: '/code/' });
  assertCleanMonitor(pendingMonitor, 'base deployment');
});

test('JavaScript-disabled navigation works without client-side features', async () => {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, javaScriptEnabled: false });
  const page = await context.newPage();
  const monitor = attachMonitor(page, rootSrv.origin);
  await page.goto(rootSrv.baseURL);
  assertEqual(await page.locator('[data-repo-card]').count(), 2, 'no-JS cards');
  assert(await page.locator('[data-repo-filter]').isHidden(), 'no-JS filter hidden');
  assert(await page.locator('[data-theme-toggle]').isHidden(), 'no-JS theme toggle hidden');
  assert(await page.locator('[data-finder-open]').isHidden(), 'no-JS finder hidden');
  await page.locator('a.card').first().click();
  await page.waitForURL(/\/atlas\/$/);
  await page.locator('.files a', { hasText: 'docs' }).first().click();
  await page.waitForURL(/\/atlas\/tree\/main\/docs\/$/);
  assert((await page.locator('.readme').textContent()).includes('Documentation'), 'no-JS directory README');
  await page.locator('.files a', { hasText: 'guide.md' }).first().click();
  await page.waitForURL(/\/atlas\/blob\/main\/docs\/guide\.md\/(?:#.*)?$/);
  assert((await page.locator('.markdown-document').textContent()).includes('Getting Started'), 'no-JS rendered markdown');
  await context.close();
  assertCleanMonitor(monitor, 'no-JS');
});

test('responsive widths have no document overflow and code/diff scroll independently', async () => {
  let pendingMonitor;
  const widths = [320, 375, 390, 768, 1024, 1440, 1920];
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    // Discover real navigation URLs from generated pages.
    await page.goto(rootSrv.baseURL + 'atlas/tree/main/docs/');
    await waitForCleanImages(page);
    const longHref = await page.locator('.files a', { hasText: 'a-very-long-documentation-file-name' }).first().getAttribute('href');
    const unicodeHref = await page.locator('.files a', { hasText: 'überblick' }).first().getAttribute('href');
    await page.goto(rootSrv.baseURL + 'atlas/log/');
    const commitHref = await page.locator('.commits a').first().getAttribute('href');
    const pages = [
      rootSrv.baseURL,
      rootSrv.baseURL + 'atlas/',
      rootSrv.baseURL + 'atlas/tree/main/docs/',
      rootSrv.baseURL + 'atlas/blob/main/src/main.go/',
      rootSrv.baseURL + 'atlas/blob/main/README.md/',
      rootSrv.origin + longHref,
      rootSrv.origin + unicodeHref,
      rootSrv.baseURL + 'atlas/log/',
      rootSrv.baseURL + 'atlas/tags/',
      rootSrv.baseURL + 'atlas/branches/',
      rootSrv.origin + commitHref,
    ];
    for (const target of pages) {
      await page.setViewportSize({ width: 320, height: 844 });
      await page.goto(target);
      await waitForCleanImages(page);
      for (const width of widths) {
        await page.setViewportSize({ width, height: 900 });
        await page.waitForTimeout(15);
        const metrics = await page.evaluate(() => {
          const doc = document.documentElement;
          const code = document.querySelector('.code-block');
          const diff = document.querySelector('.diff-pre');
          const overflowOf = (el) => el ? getComputedStyle(el).overflowX : null;
          return {
            docOverflow: doc.scrollWidth - doc.clientWidth,
            codeOverflowX: overflowOf(code),
            codeIndependent: code ? (code.scrollWidth <= code.clientWidth || ['auto', 'scroll'].includes(overflowOf(code))) : true,
            diffIndependent: diff ? (diff.scrollWidth <= diff.clientWidth || ['auto', 'scroll'].includes(overflowOf(diff))) : true,
          };
        });
        assert(metrics.docOverflow <= 1, `${target} at ${width}px document overflow ${metrics.docOverflow}`);
        assert(metrics.codeIndependent, `${target} at ${width}px code container not independently scrollable (${metrics.codeOverflowX})`);
        assert(metrics.diffIndependent, `${target} at ${width}px diff container not independently scrollable`);
      }
    }
  });
  assertCleanMonitor(pendingMonitor, 'responsive');
});

test('no broken images and all pages avoid unexpected external requests', async () => {
  let pendingMonitor;
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    for (const rel of ['', 'atlas/', 'atlas/tree/main/docs/', 'atlas/blob/main/README.md/', 'notes/']) {
      await page.goto(rootSrv.baseURL + rel);
      await waitForCleanImages(page);
      const broken = await page.evaluate(() => Array.from(document.images)
        .filter((img) => !img.complete || img.naturalWidth === 0)
        .map((img) => img.getAttribute('src')));
      assertEqual(broken.length, 0, `broken images on ${rel}: ${JSON.stringify(broken)}`);
    }
  });
  assertCleanMonitor(pendingMonitor, 'images/network');
});

test('automated accessibility scan on representative pages (light and dark)', async () => {
  let pendingMonitor;
  const pages = ['', 'atlas/', 'atlas/tree/main/docs/', 'atlas/blob/main/src/main.go/', 'atlas/log/', 'atlas/tags/'];
  const findings = [];
  await withPage({}, async (page, context, monitor) => {
    pendingMonitor = monitor;
    for (const scheme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme: scheme });
      for (const rel of pages) {
        await page.goto(rootSrv.baseURL + rel);
        await waitForCleanImages(page);
        await page.waitForFunction((want) => document.documentElement.getAttribute('data-theme') === want, scheme);
        const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
        const bad = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical');
        for (const v of bad) {
          findings.push(`${scheme} ${rel || '/'}: ${v.id} (${v.impact}) x${v.nodes.length}: ${v.help}`);
        }
      }
    }
  });
  assertCleanMonitor(pendingMonitor, 'accessibility');
  assertEqual(findings.length, 0, `serious/critical accessibility violations:\n${findings.join('\n')}`);
});

let failures = 0;
for (const t of tests) {
  const started = Date.now();
  try {
    await t.fn();
    results.push({ name: t.name, status: 'PASS', ms: Date.now() - started, detail: '' });
    console.log(`PASS ${t.name}`);
  } catch (err) {
    failures++;
    const detail = err && err.stack ? err.stack : String(err);
    results.push({ name: t.name, status: 'FAIL', ms: Date.now() - started, detail: String(err.message || err) });
    console.log(`FAIL ${t.name}\n  ${String(err.message || err).split('\n').join('\n  ')}`);
  }
}

await browser.close();
await rootSrv.close();
await baseSrv.close();

const reportPath = process.env.BROWSER_REPORT;
if (reportPath) {
  const lines = [
    '# Browser Interaction Test Results',
    '',
    `Site under test: \`${siteDir}\` (root deployment) and \`${baseSiteDir}\` (mounted at \`/code/\`).`,
    `Browser: Playwright Chromium; viewport widths tested: 320, 375, 390, 768, 1024, 1440, 1920.`,
    '',
    '| Test | Result | Duration | Detail |',
    '| --- | --- | ---: | --- |',
  ];
  for (const r of results) {
    lines.push(`| ${r.name} | ${r.status} | ${r.ms} ms | ${(r.detail || '').replace(/\|/g, '\\|').replace(/\n/g, ' ')} |`);
  }
  lines.push('', `Tests: ${results.length}, failures: ${failures}`);
  fs.writeFileSync(reportPath, lines.join('\n') + '\n');
}

console.log(`\n${results.length - failures}/${results.length} browser tests passed`);
process.exit(failures ? 1 : 0);
