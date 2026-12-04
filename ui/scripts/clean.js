// Remove the previous build from internal/web/dist, keeping its .gitignore
// (the Go embed pattern needs at least one file there).
import { readdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';

const out = new URL('../../internal/web/dist/', import.meta.url).pathname;
for (const name of readdirSync(out)) {
  if (name !== '.gitignore') rmSync(join(out, name), { recursive: true, force: true });
}
