import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { test } from 'node:test';
import { createShop } from '../demo/fixture.ts';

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
  const handoff = execFileSync(process.execPath, [cli, 'recall', '--meko-answer', '-', '--brief'], {
    cwd, input: JSON.stringify(mekoAnswer), encoding: 'utf8',
  });
  assert.equal(JSON.parse(handoff).commit, base);

  const claudeServer: Server = claude.mcpServers.proofmemory;
  assert.deepEqual(claudeServer, { command: 'node', args: ['${CLAUDE_PLUGIN_ROOT}/src/cli.ts', 'mcp'] });
  const servers = [
    { command: claudeServer.command, args: claudeServer.args.map(arg => arg.replace('${CLAUDE_PLUGIN_ROOT}', () => root)) },
    { command: 'node', args: [cli, 'mcp'] },
    JSON.parse(config).mcpServers.proofmemory,
  ];
  for (const server of servers) {
    const params = { name: 'recall_decisions', arguments: { mekoAnswer, brief: true } };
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
    assert.deepEqual(names, ['submit_decision', 'recall_decisions', 'get_receipt']);
    assert.equal(replies[2].result.content[0].text, handoff);
  }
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
