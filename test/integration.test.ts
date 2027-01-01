import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { test } from 'node:test';
import { createShop } from '../demo/fixture.ts';
import { loadLines } from '../src/vendor/ledger.ts';

type Server = { command: string; args: string[] };

function exchange(cwd: string, server: Server, messages: unknown[]) {
  const input = messages.map(message => typeof message === 'string' ? message : JSON.stringify(message)).join('\n');
  const output = execFileSync(server.command, server.args, { cwd, input, encoding: 'utf8', timeout: 15000 });
  return output.trim().split(/\r?\n/).map(line => JSON.parse(line));
}

function initialize(protocolVersion: string) {
  const clientInfo = { name: 'fixture', version: '1' };
  const params = { protocolVersion, clientInfo, capabilities: {} };
  return { jsonrpc: '2.0', id: 0, method: 'initialize', params };
}

test('both plugins share a skill and the Claude, manual Codex and generated servers run in the caller repo', async t => {
  const root = realpathSync.native(mkdtempSync(join(tmpdir(), 'proofmemory plugin ')));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const path of ['.agents/plugins', '.claude-plugin', '.codex-plugin', '.mcp.json', 'skills', 'package.json', 'src']) {
    cpSync(path, join(root, path), { recursive: true });
  }
  const json = (path: string) => JSON.parse(readFileSync(join(root, path), 'utf8'));
  const claudeEntry = json('.claude-plugin/marketplace.json').plugins[0];
  const codexEntry = json('.agents/plugins/marketplace.json').plugins[0];
  assert.equal(claudeEntry.source, './');
  assert.deepEqual(codexEntry.source, { source: 'local', path: './' });
  assert.equal(codexEntry.policy.installation, 'AVAILABLE');
  const claude = json('.claude-plugin/plugin.json');
  const codex = json('.codex-plugin/plugin.json');
  for (const [entry, manifest] of [[claudeEntry, claude], [codexEntry, codex]]) {
    assert.equal(entry.name, 'proofmemory');
    assert.equal(manifest.name, entry.name);
    assert.equal(manifest.version, json('package.json').version);
  }
  assert.equal(codex.skills, './skills/');
  const skill = readFileSync(join(root, codex.skills, 'proofmemory/SKILL.md'), 'utf8');
  assert.match(skill, /^---\r?\nname: proofmemory\r?\ndescription: .+/);
  // Codex passes plugin placeholders literally. Register the server separately.
  assert.equal(codex.mcpServers, undefined);
  assert.equal(existsSync(join(root, '.codex-plugin/mcp.json')), false);
  const cli = join(root, 'src/cli.ts');
  const config = execFileSync(process.execPath, [cli, 'mcp-config'], { cwd: root, encoding: 'utf8' });
  const generic = { command: process.execPath, args: [cli, 'mcp'] };
  assert.deepEqual(JSON.parse(config), { mcpServers: { proofmemory: generic } });

  const { repo, base, remove } = await createShop();
  t.after(remove);
  const cwd = join(repo, 'working directory');
  mkdirSync(cwd);
  const mekoAnswer = { results: [] };
  const handoff = execFileSync(process.execPath, [cli, 'recall', '--meko-answer', '-', '--brief', '--explain'], {
    cwd, input: JSON.stringify(mekoAnswer), encoding: 'utf8',
  });
  assert.equal(JSON.parse(handoff).commit, base);

  const [start] = claude.hooks.SessionStart;
  const [hook] = start.hooks;
  assert.equal(hook.type, 'command');
  assert.equal(hook.command, 'proofmemory');
  assert.deepEqual(hook.args, ['brief', 'show', '--max-bytes', '8000']);
  // Run the installed proofmemory binary when available; CI's Node job has no Go toolchain.
  const probe = spawnSync(hook.command, ['--help'], { stdio: 'ignore', timeout: 5000 });
  const installed = (probe.error as NodeJS.ErrnoException | undefined)?.code !== 'ENOENT';
  const show = () => installed
    ? execFileSync(hook.command, hook.args, { cwd, encoding: 'utf8' })
    : execFileSync(process.execPath, [cli, ...hook.args], { cwd, encoding: 'utf8' });
  if (!installed) {
    t.diagnostic('proofmemory is not on PATH; ran hook args and MCP checks with src/cli.ts');
  }
  assert.equal(show(), '');
  execFileSync(process.execPath, [cli, 'brief', 'goal', 'Check the shop'], { cwd });
  for (const source of ['startup', 'resume', 'clear', 'compact']) {
    assert.match(source, new RegExp(start.matcher));
  }
  assert.match(show(), /Check the shop/);

  const claudeServer: Server = claude.mcpServers.proofmemory;
  assert.deepEqual(claudeServer, { command: 'proofmemory', args: ['mcp'] });
  const servers = [
    ...(installed ? [claudeServer] : []),
    { command: 'node', args: [cli, 'mcp'] },
    JSON.parse(config).mcpServers.proofmemory,
  ];
  for (const server of servers) {
    const params = { name: 'recall_decisions', arguments: { mekoAnswer, brief: true, explain: true } };
    const replies = exchange(cwd, server, [
      initialize('2025-06-18'),
      { jsonrpc: '2.0', method: 'notifications/initialized' },
      { jsonrpc: '2.0', id: 'list', method: 'tools/list' },
      { jsonrpc: '2.0', id: 2, method: 'tools/call', params },
    ]);
    assert.deepEqual(replies.map(reply => reply.id), [0, 'list', 2]);
    assert.equal(replies[0].result.protocolVersion, '2025-06-18');
    assert.deepEqual(replies[0].result.capabilities, { tools: {} });
    const names = replies[1].result.tools.map((tool: { name: string }) => tool.name);
    assert.deepEqual(names, ['submit_decision', 'recall_decisions', 'get_receipt', 'get_brief', 'update_brief']);
    assert.equal(replies[2].result.content[0].text, handoff);
  }
});

test('MCP reads the same brief, adds and closes notes, and cannot change the goal', async t => {
  const { repo, remove } = await createShop();
  t.after(remove);
  const cli = resolve('src/cli.ts');
  const call = (name: string, args: object) => ({
    jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args },
  });
  const run = (...requests: object[]) => exchange(repo, { command: process.execPath, args: [cli, 'mcp'] }, requests)
    .map(reply => reply.result);
  const get = (args = {}) => call('get_brief', args);
  const update = (args: object) => call('update_brief', args);
  assert.equal(run(get())[0].content[0].text, '');
  const goalId = execFileSync(process.execPath, [cli, 'brief', 'goal', 'Original'], { cwd: repo, encoding: 'utf8' }).trim();
  const note = { action: 'add', kind: 'next', text: 'Review orders', agent: 'B', goalId };
  const [added, read] = run(update(note), get());
  const id = added.content[0].text;
  const output = execFileSync(process.execPath, [cli, 'brief', 'show'], { cwd: repo, encoding: 'utf8' });
  assert.equal(read.content[0].text, output);
  assert.ok(output.includes(id));
  assert.ok(output.includes(goalId));
  assert.match(output, /^\[unproven\] next .*Review orders/m);
  const replies = run(
    get({ maxBytes: -1 }), get({ maxBytes: '1' }), get({ maxBytes: 1 }), get({ goal: 'Other' }),
    update({ action: 'goal', text: 'Other' }), update({ ...note, kind: 'goal' }), update({ ...note, replace: true }),
    update({ ...note, kind: 'close' }), update({ ...note, text: [] }), update({ ...note, agent: null }),
    update({ action: 'close', id, text: 'Other' }), update({ action: 'close', id: [id] }),
    update({ ...note, goalId: null }), update({ ...note, goalId: 'stale', text: 'Late' }),
    update({ action: 'close', id, goalId: 'stale' }),
    update({ action: 'close', id, goalId }), get({ maxBytes: 500 }),
  );
  const final = replies.pop().content[0].text;
  assert.equal(replies.pop().isError, undefined);
  assert.ok(replies.every(result => result.isError === true));
  assert.match(final, /Original/);
  assert.doesNotMatch(final, /Review orders|Other/);
  const { records } = loadLines(join(repo, '.git/proofmemory/brief.jsonl'));
  assert.deepEqual(records.map(row => [row.kind, row.agent]), [['goal', 'cli'], ['next', 'B'], ['close', 'mcp']]);
});

test('stdio get_receipt rejects non-string IDs and extra fields without losing the next request', () => {
  const server = { command: process.execPath, args: [resolve('src/cli.ts'), 'mcp'] };
  const id = 'PM-573ada7cc5c867e5';
  const requests = [{ id: [id] }, { id, extra: true }, { id }].map((args, index) => ({
    jsonrpc: '2.0', id: index, method: 'tools/call', params: { name: 'get_receipt', arguments: args },
  }));
  const [array, extra, valid] = exchange(process.cwd(), server, requests);
  assert.equal(array.result.isError, true);
  assert.equal(extra.result.isError, true);
  assert.equal(JSON.parse(valid.result.content[0].text).receipt.id, id);
});

test('stdio negotiates a tested version and recovers from malformed requests', () => {
  const server = { command: process.execPath, args: [resolve('src/cli.ts'), 'mcp'] };
  const [start, ...replies] = exchange(process.cwd(), server, [
    initialize('2099-01-01'),
    { jsonrpc: '2.0', method: 'notifications/initialized' },
    { jsonrpc: '2.0', method: 'notifications/unknown' },
    '{',
    null,
    { id: 1, method: 'ping' },
    { jsonrpc: '2.0', id: null, method: 'ping' },
    { jsonrpc: '2.0', id: {}, method: 'ping' },
    { jsonrpc: '2.0', id: 2, method: 42 },
    { jsonrpc: '2.0', id: 3, method: 'unknown' },
    { jsonrpc: '2.0', id: 4, method: 'initialize', params: { protocolVersion: 1 } },
    { jsonrpc: '2.0', id: 5, method: 'tools/list', params: [] },
    { jsonrpc: '2.0', id: 6, method: 'tools/call' },
    { jsonrpc: '2.0', id: 7, method: 'tools/call', params: { name: 'submit_decision', arguments: null } },
    { jsonrpc: '2.0', id: 'alive', method: 'ping' },
  ]);
  assert.equal(start.result.protocolVersion, '2025-06-18');
  assert.deepEqual(replies.pop(), { jsonrpc: '2.0', id: 'alive', result: {} });
  assert.deepEqual(replies.map(reply => [reply.id, reply.error.code]), [
    [null, -32700], [null, -32600], [null, -32600], [null, -32600], [null, -32600], [null, -32600],
    [3, -32601], [4, -32602], [5, -32602], [6, -32602], [7, -32602],
  ]);
});
