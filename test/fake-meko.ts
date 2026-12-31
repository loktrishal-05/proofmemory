// A stand-in HTTP server for tests only. The product never uses it. Arguments follow the live schemas read on 27 Dec 2026.
import { createServer } from 'node:http';
import { createHash } from 'node:crypto';
import type { AddressInfo } from 'node:net';
import { Meko } from '../src/meko.ts';

type Json = Record<string, any>;

const schemas: Record<string, string[]> = {
  conversation_create: ['agent_id', 'datapack_id', 'metadata', 'run_id', 'session_id', 'title'],
  memory_add: ['agent_id', 'conversation_id', 'datapack_id', 'messages', 'metadata', 'run_id', 'text'],
  memory_get_all: ['agent_id', 'conversation_id', 'datapack_id', 'mine', 'page', 'page_size', 'promoted', 'run_id', 'user_id'],
  memory_promote: ['agent_id', 'conversation_id', 'datapack_id', 'memory_ids'],
  knowledgebase_search: ['agent_id', 'conversation_id', 'datapack_id', 'limit', 'query', 'skip_conversation'],
  conversation_add_message: ['agent_id', 'conversation_id', 'datapack_id', 'input', 'metadata', 'output', 'plan', 'reasoning', 'seed'],
  knowledgebase_upload_document: ['agent_id', 'content_hash', 'content_head_base64', 'conversation_id', 'datapack_id', 'filename', 'size'],
  knowledgebase_document_status: ['agent_id', 'conversation_id', 'datapack_id', 'document_key'],
  artifact_put: ['agent_id', 'content_base64', 'content_type', 'conversation_id', 'datapack_id', 'filename'],
};

export async function startFakeMeko() {
  const state = {
    private: [] as Json[],
    promoted: [] as Json[],
    files: [] as string[],
    calls: [] as string[],
    requests: [] as { name: string; args: Json }[],
    schemas,
    afterCall: (_name: string) => {},
    // Do the work for this tool, then drop the connection, as a lost reply would.
    loseReplyOf: '',
  };

  const origin = () => `http://127.0.0.1:${(server.address() as AddressInfo).port}`;

  function run(name: string, args: Json): Json {
    switch (name) {
      case 'conversation_create':
        return { id: 'c1' };
      case 'artifact_put':
        return { content_hash: 'h' };
      case 'memory_add':
        state.private.push({ id: `m${state.private.length + 1}`, data: args.text });
        return { results: [] };
      case 'memory_get_all': {
        // One row per page, so the client has to follow total_pages.
        const rows = args.promoted ? state.promoted : state.private;
        const page = rows.slice(args.page - 1, args.page);
        return { [args.promoted ? 'promoted_memories' : 'memories']: page, total_pages: Math.max(rows.length, 1) };
      }
      case 'memory_promote': {
        const moved = state.private.filter(row => args.memory_ids.includes(row.id));
        state.private = state.private.filter(row => !args.memory_ids.includes(row.id));
        state.promoted.push(...moved);
        return { inserted_ids: args.memory_ids };
      }
      case 'conversation_add_message':
        return { id: args.seed };
      case 'knowledgebase_upload_document': {
        const known = state.files.some(file => createHash('sha256').update(file).digest('hex') === args.content_hash);
        return known ? { already_uploaded: true, url: '' } : { url: `${origin()}/upload`, fields: { policy: 'p' }, key: 'k1' };
      }
      case 'knowledgebase_document_status':
        return { state: 'completed' };
      default: {
        const memories = state.promoted.map(row => ({ chunk_text: row.data, metadata_filters: { source: 'memory', memory_id: row.id } }));
        const files = state.files.map((file, i) => ({ document_id: `d${i + 1}`, chunk_text: file, metadata_filters: {} }));
        return { results: [...memories, ...files] };
      }
    }
  }

  const server = createServer(async (request, response) => {
    let body = '';
    for await (const chunk of request) {
      body += chunk;
    }
    if (request.url === '/upload') {
      const form = await new Response(body, { headers: { 'content-type': request.headers['content-type']! } }).formData();
      state.files.push(await (form.get('file') as File).text());
      response.writeHead(204).end();
      return;
    }
    const message = JSON.parse(body);
    if (request.headers.authorization !== 'Bearer test-key') {
      response.writeHead(401).end();
      return;
    }
    if (message.id === undefined) {
      response.writeHead(202).end();
      return;
    }
    let result: Json = { protocolVersion: '2025-06-18', capabilities: {}, serverInfo: {} };
    if (message.method === 'tools/list') {
      const tools = Object.entries(state.schemas).map(([name, keys]) => (
        { name, inputSchema: { properties: Object.fromEntries(keys.map(key => [key, {}])) } }
      ));
      result = { tools };
    }
    if (message.method === 'tools/call') {
      const { name, arguments: args } = message.params;
      state.calls.push(name);
      state.requests.push({ name, args });
      const unknown = Object.keys(args).filter(key => !state.schemas[name]?.includes(key));
      const value = unknown.length > 0 ? { error: `unknown arguments: ${unknown}` } : run(name, args);
      state.afterCall(name);
      result = { content: [{ type: 'text', text: JSON.stringify(value) }] };
      if (state.loseReplyOf === name) {
        state.loseReplyOf = '';
        request.socket.destroy();
        return;
      }
    }
    response.setHeader('content-type', 'text/event-stream');
    response.setHeader('mcp-session-id', 's1');
    response.end(`event: message\ndata: ${JSON.stringify({ jsonrpc: '2.0', id: message.id, result })}\n\n`);
  });
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
  const url = `${origin()}/mcp`;
  const connect = (key = 'test-key') => new Meko(key, 'd1', url);
  const stop = () => {
    server.closeAllConnections();
    server.close();
  };
  return { state, connect, stop, url };
}
