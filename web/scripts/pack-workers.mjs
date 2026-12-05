import { readdir, readFile, unlink, writeFile } from 'node:fs/promises';
import { extname, join } from 'node:path';
import { fileURLToPath, URL } from 'node:url';
import { gzipSync } from 'node:zlib';

const compressibleExts = new Set([
  '.js',
  '.mjs',
  '.css',
  '.json',
  '.svg',
  '.ttf',
  '.wasm',
  '.map',
  '.txt',
]);

async function walkAndPack(dir, isRoot = false) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      await walkAndPack(full, false);
      continue;
    }
    if (!entry.isFile()) continue;
    if (
      isRoot &&
      (entry.name === 'index.html' || entry.name === 'plugin-frame.html')
    ) {
      continue;
    }
    const ext = extname(entry.name).toLowerCase();
    if (!compressibleExts.has(ext)) continue;
    const data = await readFile(full);
    if (data.length < 1024) continue;
    const compressed = gzipSync(data, { level: 9 });
    if (compressed.length >= data.length) continue;
    await writeFile(full + '.gz', compressed);
    await unlink(full);
  }
}

const distDir = fileURLToPath(new URL('../dist/', import.meta.url));
await walkAndPack(distDir, true);
