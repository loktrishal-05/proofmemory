// MCP server over stdio. Agents can submit, recall and read. Sharing is left out on purpose: a human does that.
import { createInterface } from 'node:readline';
import { serializeRecall } from './context.ts';
import { decisionSchema, submit } from './gate.ts';
import { recallDecisions, receiptDetails } from './memory.ts';

type Json = Record<string, any>;

const text = (description: string) => ({ type: 'string', description });

const tools = [
  {
    name: 'submit_decision',
    description: 'Test a team decision. It is verified only if its test fails without the patch and passes with it. '
      + 'Returns id, verdict and detail. Use get_receipt for evidence. A human must share verified decisions.',
    inputSchema: decisionSchema,
  },
  {
    name: 'recall_decisions',
    description: 'Get proven team rules before you design, edit or review code. Each rule is re-tested at the commit you name. '
      + 'First pass query: ProofMemory searches Meko itself, so unchecked memories never reach you. This needs an API key. '
      + 'Without one, call Meko knowledgebase_search and pass its whole answer as mekoAnswer alone. '
      + 'Its documents are unverifiedGuidance. Only direct searches can return approvedStandards. '
      + 'Synchronise the trusted ledger for missingReceiptIds. Cite the receipt id of any rule you follow.',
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
        brief: { type: 'boolean', description: 'Return compact rules. Use get_receipt for reasons, attribution and tests.' },
        maxResponseBytes: { type: 'integer', minimum: 0, description: 'UTF-8 byte limit for the complete JSON response text.' },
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
    case 'submit_decision': {
      const { id, verdict, detail } = await submit(repo, args);
      return JSON.stringify({ id, verdict, detail });
    }
    case 'recall_decisions':
      return serializeRecall(await recallDecisions(repo, args));
    case 'get_receipt':
      if (typeof args.id !== 'string' || !args.id.trim() || Object.keys(args).length !== 1) {
        throw new Error('get_receipt requires only a string id');
      }
      return JSON.stringify(receiptDetails(repo, args.id), null, 2);
    default:
      throw new Error(`Unknown tool: ${name}`);
  }
}

function isObject(value: unknown): value is Json {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

async function handle(repo: string, { method, params = {} }: Json) {
  const invalid = { error: { code: -32602, message: 'Invalid params' } };
  if (!isObject(params)) {
    return invalid;
  }
  switch (method) {
    case 'initialize':
      if (typeof params.protocolVersion !== 'string' || !params.protocolVersion) {
        return invalid;
      }
      return { result: {
        protocolVersion: '2025-06-18',
        capabilities: { tools: {} },
        serverInfo: { name: 'proofmemory', version: '0.1.0' },
      } };
    case 'ping':
      return { result: {} };
    case 'tools/list':
      return { result: { tools } };
    case 'tools/call':
      if (typeof params.name !== 'string' || !params.name ||
          (params.arguments !== undefined && !isObject(params.arguments))) {
        return invalid;
      }
      try {
        const text = await callTool(repo, params.name, params.arguments ?? {});
        return { result: { content: [{ type: 'text', text }] } };
      } catch (error) {
        const text = (error as Error).message;
        return { result: { isError: true, content: [{ type: 'text', text }] } };
      }
    default:
      return { error: { code: -32601, message: 'Unknown method' } };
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
    if (!isObject(request) || request.jsonrpc !== '2.0' || typeof request.method !== 'string'
        || (request.id !== undefined && typeof request.id !== 'string' && !Number.isInteger(request.id))) {
      write({ id: null, error: { code: -32600, message: 'Invalid request' } });
      continue;
    }
    if (request.id !== undefined) {
      write({ id: request.id, ...await handle(repo, request) });
    }
  }
}
