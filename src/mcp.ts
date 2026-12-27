// MCP server over stdio. Agents can submit, recall and read. Sharing is left out on purpose: a human does that.
import { createInterface } from 'node:readline';
import { decisionSchema, submit } from './gate.ts';
import { recall } from './memory.ts';
import { Meko } from './meko.ts';
import { receipts } from './store.ts';

type Json = Record<string, any>;

const text = (description: string) => ({ type: 'string', description });

const tools = [
  {
    name: 'submit_decision',
    description: 'Test a team decision. It is verified only if its test fails without the patch and passes with it. '
      + 'A verified decision still waits for a human to share it.',
    inputSchema: decisionSchema,
  },
  {
    name: 'recall_decisions',
    description: 'Find proven team rules in Meko before you design, edit or review code. Each rule was re-tested at the commit you name. '
      + 'Cite the receipt id of any rule you follow.',
    inputSchema: {
      type: 'object',
      additionalProperties: false,
      required: ['query'],
      properties: { query: text('What you are about to work on.'), ref: text('Commit or branch. Default HEAD.') },
    },
  },
  {
    name: 'get_receipt',
    description: 'Read one receipt, with its evidence and test.',
    inputSchema: { type: 'object', additionalProperties: false, required: ['id'], properties: { id: text('Receipt id, PM-...') } },
  },
];

async function callTool(repo: string, name: string, args: Json) {
  switch (name) {
    case 'submit_decision':
      return submit(repo, args);
    case 'recall_decisions': {
      if (typeof args.query !== 'string' || !args.query.trim()) {
        throw new Error('query is required');
      }
      if (args.ref !== undefined && typeof args.ref !== 'string') {
        throw new Error('ref must be text');
      }
      return recall(repo, args.query, args.ref ?? 'HEAD', Meko.fromEnvironment());
    }
    case 'get_receipt': {
      const found = receipts(repo).get(String(args.id));
      if (!found) {
        throw new Error('No such receipt');
      }
      return { status: found.status, receipt: found.receipt };
    }
    default:
      throw new Error(`Unknown tool: ${name}`);
  }
}

async function handle(repo: string, request: Json) {
  switch (request.method) {
    case 'initialize':
      return {
        protocolVersion: request.params?.protocolVersion ?? '2025-06-18',
        capabilities: { tools: {} },
        serverInfo: { name: 'proofmemory', version: '0.1.0' },
      };
    case 'ping':
      return {};
    case 'tools/list':
      return { tools };
    case 'tools/call':
      try {
        const result = await callTool(repo, request.params?.name, request.params?.arguments ?? {});
        return { content: [{ type: 'text', text: JSON.stringify(result, null, 2) }] };
      } catch (error) {
        return { isError: true, content: [{ type: 'text', text: (error as Error).message }] };
      }
    default:
      return undefined;
  }
}

export async function serve(repo: string) {
  const write = (message: Json) => process.stdout.write(`${JSON.stringify({ jsonrpc: '2.0', ...message })}\n`);
  for await (const line of createInterface({ input: process.stdin })) {
    if (!line.trim()) {
      continue;
    }
    let request: Json;
    try {
      request = JSON.parse(line);
    } catch {
      write({ id: null, error: { code: -32700, message: 'Invalid JSON' } });
      continue;
    }
    if (request?.id === undefined || request.id === null) {
      continue;
    }
    const result = await handle(repo, request);
    write(result ? { id: request.id, result } : { id: request.id, error: { code: -32601, message: 'Unknown method' } });
  }
}
