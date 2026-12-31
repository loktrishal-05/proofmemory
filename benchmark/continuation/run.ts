import { createServer } from 'node:net';
import { once } from 'node:events';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { run } from './experiment.ts';
import { report } from './report.ts';
import { disposable, preflight } from './workspace.ts';

const root = fileURLToPath(new URL('../../results/benchmark/continuation/', import.meta.url));
const [mode, ...extra] = process.argv.slice(2);
if (extra.length || !['--dry-run', '--execute', '--report'].includes(mode!)) {
  throw new Error('Choose exactly one of --dry-run, --execute or --report');
}

if (mode === '--report') {
  if (existsSync(join(root, 'plan.json'))) {
    console.log(report(root));
  } else {
    console.log('No real continuation results recorded.');
  }
} else if (mode === '--dry-run') {
  await disposable(async dir => {
    await run(dir, true);
    console.log(report(dir));
  });
} else {
  await preflight();
  // An abstract Linux socket is released even on a hard crash.
  const lock = createServer();
  lock.listen('\0proofmemory-continuation-' + process.getuid!());
  await once(lock, 'listening');
  try {
    await run(root, false);
    console.log(report(root));
  } finally {
    lock.close();
  }
}
