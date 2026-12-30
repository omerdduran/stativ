import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.xml': 'application/xml; charset=utf-8',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  '.svg': 'image/svg+xml',
  '.woff2': 'font/woff2',
  '.zip': 'application/zip',
  '.txt': 'text/plain; charset=utf-8',
  '.md': 'text/markdown; charset=utf-8',
};

export async function startSiteServer(siteDir, prefix = '/') {
  const root = path.resolve(siteDir);
  const normalizedPrefix = prefix.endsWith('/') ? prefix : prefix + '/';
  const server = http.createServer((req, res) => {
    try {
      const u = new URL(req.url, 'http://localhost');
      let p = decodeURIComponent(u.pathname);
      if (!p.startsWith(normalizedPrefix)) {
        res.writeHead(404, { 'content-type': 'text/plain' });
        res.end('not found');
        return;
      }
      let rel = p.slice(normalizedPrefix.length);
      if (rel === '' || rel.endsWith('/')) rel += 'index.html';
      const target = path.resolve(root, rel);
      const relCheck = path.relative(root, target);
      if (relCheck === '..' || relCheck.startsWith('..' + path.sep) || path.isAbsolute(relCheck)) {
        res.writeHead(403, { 'content-type': 'text/plain' });
        res.end('forbidden');
        return;
      }
      fs.stat(target, (err, st) => {
        if (err || !st.isFile()) {
          res.writeHead(404, { 'content-type': 'text/plain' });
          res.end('not found');
          return;
        }
        res.writeHead(200, {
          'content-type': MIME[path.extname(target).toLowerCase()] || 'application/octet-stream',
          'content-length': st.size,
        });
        if (req.method === 'HEAD') {
          res.end();
          return;
        }
        fs.createReadStream(target).pipe(res);
      });
    } catch (e) {
      res.writeHead(500, { 'content-type': 'text/plain' });
      res.end('server error');
    }
  });
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const addr = server.address();
  const baseURL = `http://127.0.0.1:${addr.port}`;
  return {
    origin: baseURL,
    baseURL: baseURL + normalizedPrefix,
    prefix: normalizedPrefix,
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}
