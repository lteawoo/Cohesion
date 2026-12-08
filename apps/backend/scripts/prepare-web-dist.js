import path from 'path';
import { gzipSync } from 'node:zlib';
import { fileURLToPath } from 'url';
import fsExtra from 'fs-extra';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const backendDir = path.resolve(scriptDir, '..');
const frontendDistPath = path.resolve(backendDir, '..', 'frontend', 'dist');
const backendWebDistPath = path.resolve(backendDir, 'dist', 'web');

if (!fsExtra.existsSync(frontendDistPath)) {
  console.error(`[Build] Frontend build not found at ${frontendDistPath}. Please build the frontend first.`);
  process.exit(1);
}

fsExtra.emptyDirSync(backendWebDistPath);
fsExtra.copySync(frontendDistPath, backendWebDistPath);

const assetsDir = path.join(backendWebDistPath, 'assets');
for (const entry of fsExtra.readdirSync(assetsDir, { withFileTypes: true })) {
  if (entry.isFile() && /\.(?:m?js|css)$/.test(entry.name)) {
    const asset = path.join(assetsDir, entry.name);
    fsExtra.writeFileSync(asset + '.gz', gzipSync(fsExtra.readFileSync(asset), { level: 9 }));
  }
}

console.log(`[Build] Frontend assets copied to ${backendWebDistPath}`);
