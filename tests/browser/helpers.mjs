import { chromium } from 'playwright';

export async function launchBrowser() {
  const executablePath = process.env.CHROMIUM_PATH || undefined;
  return chromium.launch({
    headless: true,
    executablePath,
    args: ['--no-sandbox', '--disable-dev-shm-usage'],
  });
}

export function attachMonitor(page, origin, allowedPrefix = '/') {
  const monitor = {
    consoleErrors: [],
    pageErrors: [],
    unexpectedRequests: [],
    failedRequests: [],
    badResponses: [],
    requests: [],
  };
  page.on('console', (msg) => {
    if (msg.type() === 'error') monitor.consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => monitor.pageErrors.push(String(err)));
  page.on('request', (req) => {
    const u = new URL(req.url());
    monitor.requests.push(u.pathname);
    if (u.origin !== origin) {
      monitor.unexpectedRequests.push(req.url());
      return;
    }
    if (allowedPrefix !== '/' && !u.pathname.startsWith(allowedPrefix)) {
      monitor.unexpectedRequests.push(req.url());
    }
  });
  page.on('requestfailed', (req) => {
    const u = new URL(req.url());
    if (u.pathname.endsWith('/favicon.ico')) return;
    const err = req.failure()?.errorText || 'failed';
    // Navigating away can legitimately abort in-flight image/favicon/asset
    // requests; real network failures and 4xx/5xx responses are still tracked.
    if (err === 'net::ERR_ABORTED') return;
    monitor.failedRequests.push(`${req.url()} (${err})`);
  });
  page.on('response', (resp) => {
    const u = new URL(resp.url());
    if (u.pathname.endsWith('/favicon.ico')) return;
    if (resp.status() >= 400) {
      monitor.badResponses.push(`${resp.status()} ${resp.url()}`);
    }
  });
  return monitor;
}

export function assertCleanMonitor(monitor, where) {
  const problems = [];
  if (monitor.consoleErrors.length) problems.push(`console errors: ${JSON.stringify(monitor.consoleErrors)}`);
  if (monitor.pageErrors.length) problems.push(`page errors: ${JSON.stringify(monitor.pageErrors)}`);
  if (monitor.unexpectedRequests.length) problems.push(`unexpected requests: ${JSON.stringify(monitor.unexpectedRequests)}`);
  if (monitor.failedRequests.length) problems.push(`failed requests: ${JSON.stringify(monitor.failedRequests)}`);
  if (monitor.badResponses.length) problems.push(`HTTP >=400 responses: ${JSON.stringify(monitor.badResponses)}`);
  if (problems.length) {
    throw new Error(`${where}: ${problems.join('; ')}`);
  }
}

export function assert(cond, msg) {
  if (!cond) throw new Error(msg || 'assertion failed');
}

export function assertEqual(actual, expected, msg) {
  if (actual !== expected) {
    throw new Error(`${msg || 'assertEqual'}: got ${JSON.stringify(actual)}, want ${JSON.stringify(expected)}`);
  }
}

export async function waitForCleanImages(page) {
  await page.evaluate(async () => {
    if (document.fonts && document.fonts.ready) await document.fonts.ready;
    const imgs = Array.from(document.images || []);
    await Promise.all(imgs.map((img) => img.complete ? null : new Promise((resolve) => {
      img.addEventListener('load', resolve, { once: true });
      img.addEventListener('error', resolve, { once: true });
    })));
  });
}
