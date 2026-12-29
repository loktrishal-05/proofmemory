// MCP server over stdio. Agents can submit, recall and read. Sharing is left out on purpose: a human does that.
import { createInterface } from 'node:readline';
import { decisionSchema, submit } from './gate.ts';
import { recall, recallOptions } from './memory.ts';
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
    description: 'Get proven team rules before you design, edit or review code. Each rule is re-tested at the commit you name. '
      + 'First pass query: ProofMemory searches Meko itself, so unchecked memories never reach you. This needs an API key. '
      + 'Without one, call Meko knowledgebase_search and pass its whole answer as mekoAnswer. Cite the receipt id of any rule you follow.',
    inputSchema: {
      type: 'object',
      additionalProperties: false,
      properties: {
        mekoAnswer: { type: 'object', description: 'The whole JSON answer of Meko knowledgebase_search.' },
        query: text('What you are about to work on.'),
        paths: {
          type: 'array',
          items: text('Changed file relative to the repository root.'),
          description: 'Prioritize rules that cover any of these files.',
        },
        maxBytes: { type: 'integer', minimum: 0, description: 'UTF-8 byte budget for claims, reasons and standards together.' },
        ref: text('Commit or branch. Default HEAD.'),
      },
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
      if (args.ref !== undefined && typeof args.ref !== 'string') {
        throw new Error('ref must be text');
      }
      const options = recallOptions(args.paths, args.maxBytes);
      let answer = args.mekoAnswer;
      if (answer === undefined) {
        if (typeof args.query !== 'string' || !args.query.trim()) {
          throw new Error('mekoAnswer or query is required');
        }
        answer = await Meko.fromEnvironment().search(args.query, 20);
      }
      return recall(repo, answer, args.ref ?? 'HEAD', options);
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
