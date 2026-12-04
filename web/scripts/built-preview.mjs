import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { preview } from 'vite';

const root = fileURLToPath(new URL('..', import.meta.url));

// Serve the built dist on a random loopback port for self-contained browser checks.
// Run `bun run build` first; the preview never proxies to a real backend.
export async function startBuiltPreview() {
  const outDir = path.join(root, 'dist');
  if (!fs.existsSync(path.join(outDir, 'index.html'))) {
    throw new Error('dist/index.html not found: run `bun run build` first');
  }
  const server = await preview({
    root,
    configFile: false,
    logLevel: 'warn',
    build: { outDir },
    preview: { host: '127.0.0.1', port: 0, strictPort: false, open: false },
  });
  const address = server.httpServer.address();
  const base = `http://127.0.0.1:${address.port}`;
  return {
    base,
    close: () =>
      new Promise((resolve) => {
        server.httpServer.close(() => resolve());
        server.httpServer.closeAllConnections?.();
      }),
  };
}
