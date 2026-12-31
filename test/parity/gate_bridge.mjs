import { readFileSync } from 'node:fs';
import { counter } from '../../src/counter.ts';
import { decisionSchema, submit } from '../../src/gate.ts';
import { codeMap } from '../../src/map.ts';
import { git, readTap, runTests, stagedCommit } from '../../src/run.ts';
import { audit, record } from '../../src/store.ts';

const request = JSON.parse(readFileSync(process.argv[2], 'utf8'));
if (request.at) {
  const RealDate = Date;
  globalThis.Date = class extends RealDate {
    constructor(...args) {
      super(...(args.length ? args : [request.at]));
    }
  };
}
Object.assign(process.env, request.env);
const { command, repo } = request;
try {
  let result;
  switch (command) {
    case 'record':
      result = record(repo, request.entry);
      break;
    case 'git-path':
      result = await git(repo, ['--version'], { PATH: repo });
      break;
    case 'submit':
      result = await submit(repo, request.decision);
      break;
    case 'counter':
      result = await counter(repo, request.id, request.patches, request.ref);
      break;
    case 'map':
      result = await codeMap(repo, request.file, request.ref);
      break;
    case 'run':
      result = await runTests(repo, request.files, request.seed);
      break;
    case 'tap':
      result = request.outputs.map(readTap);
      break;
    case 'staged':
      result = await stagedCommit(repo, request.base);
      break;
    case 'schema':
      result = decisionSchema;
      break;
    case 'audit':
      result = audit(repo);
      break;
    default:
      throw new Error('Unknown proof gate bridge command');
  }
  process.stdout.write(JSON.stringify({ result }));
} catch (err) {
  process.stdout.write(JSON.stringify({ kind: err.constructor.name, message: err.message, code: err.code }));
}
