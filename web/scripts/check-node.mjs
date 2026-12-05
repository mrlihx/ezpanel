import console from 'node:console';
import { readFileSync } from 'node:fs';
import process from 'node:process';
import { URL } from 'node:url';

const manifest = JSON.parse(
  readFileSync(new URL('../package.json', import.meta.url), 'utf8'),
);
const range = manifest.engines.node;
const [, minimum, maximumMajor] = /^>=(\d+\.\d+\.\d+) <(\d+)$/.exec(range);
const [major, minor, patch] = process.versions.node.split('.').map(Number);
const [minMajor, minMinor, minPatch] = minimum.split('.').map(Number);
const supported =
  major < Number(maximumMajor) &&
  (major > minMajor ||
    (major === minMajor &&
      (minor > minMinor || (minor === minMinor && patch >= minPatch))));
if (!supported) {
  console.error(
    `Node.js ${range} required (found ${process.versions.node}). Run nvm use.`,
  );
  process.exitCode = 1;
}
