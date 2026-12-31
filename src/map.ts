import { posix } from 'node:path';
import { InvalidInput, isTest, matchesPath, normalPath } from './gate.ts';
import { git, mapLimit, resolveCommit } from './run.ts';
import { receipts } from './store.ts';

const extensions = ['.js', '.mjs', '.cjs', '.jsx', '.ts', '.mts', '.cts', '.tsx'];

function isSource(path: string) {
  return extensions.includes(posix.extname(path));
}

// Consume whole comments and literals so their contents cannot introduce imports.
function* specifiers(source: string) {
  const tokens = source.match(/\/\/[^\r\n]*|\/\*[\s\S]*?\*\/|"(?:\\[\s\S]|[^"\\])*"|'(?:\\[\s\S]|[^'\\])*'|`(?:\\[\s\S]|[^`\\])*`|[\w$]+|\S/g) ?? [];
  const code = tokens.filter(token => !token.startsWith('//') && !token.startsWith('/*'));
  for (const [i, token] of code.entries()) {
    if (!/^['"]\.\.?(?:\/|['"]$)/.test(token) || token.includes('\\')) {
      continue;
    }
    const previous = code[i - 1];
    const requireCall = previous === '(' && code[i - 2] === 'require' && code[i - 3] !== '.' && code[i + 1] === ')';
    if (previous === 'import' || previous === 'from' || requireCall) {
      yield token.slice(1, -1);
    }
  }
}

function resolveImport(files: Set<string>, from: string, specifier: string) {
  const path = posix.join(posix.dirname(from), specifier);
  if (files.has(path)) {
    return path;
  }
  const index = posix.join(path, 'index');
  const bases = /(?:^|\/)\.\.?$/.test(specifier) ? [index] : [path, index];
  const candidates = bases
    .flatMap(base => extensions.map(ext => base + ext))
    .filter(candidate => files.has(candidate));
  return candidates.length === 1 ? candidates[0] : undefined;
}

export async function codeMap(repo: string, input: string, ref: string) {
  const file = normalPath(input.replaceAll('\\', '/'));
  if (!isSource(file)) {
    throw new InvalidInput('Expected a JavaScript or TypeScript file');
  }
  const commit = await resolveCommit(repo, ref);
  const tree = await git(repo, ['ls-tree', '-rz', commit]);
  const files = new Set<string>();
  for (const entry of tree.split('\0')) {
    if (entry.startsWith('100')) {
      files.add(entry.slice(entry.indexOf('\t') + 1));
    }
  }
  if (!files.has(file)) {
    throw new InvalidInput(`File not found at ${ref}: ${file}`);
  }

  const imports = new Set<string>();
  const importers = new Set<string>();
  await mapLimit([...files].filter(isSource), async path => {
    const source = await git(repo, ['cat-file', 'blob', `${commit}:${path}`]);
    for (const specifier of specifiers(source)) {
      const target = resolveImport(files, path, specifier);
      if (target && path === file) {
        imports.add(target);
      }
      if (target === file) {
        importers.add(path);
      }
    }
  });

  const callers = [...importers].sort();
  const covering = [...receipts(repo).values()]
    .filter(({ receipt }) => matchesPath(receipt.paths, file))
    .map(({ receipt, status }) => ({ id: receipt.id, ruleKey: receipt.ruleKey, status }));
  return {
    file, ref, imports: [...imports].sort(), importers: callers,
    tests: callers.filter(path => isTest(path.replace(/x$/, ''))),
    receipts: covering,
    note: 'Incomplete: misses dynamic imports, computed paths and aliases. Status comes from the ledger, without replay.',
  };
}
