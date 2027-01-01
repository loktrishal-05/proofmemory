// A small client for the hosted Meko MCP server. There is no local fallback: if Meko fails, this throws.
// Tool names and arguments follow the live server's schemas, read on 27 Dec 2026.
import { createHash } from 'node:crypto';

const defaultUrl = 'https://mcp.mekodata.ai/mcp';
const agentId = 'proofmemory:gate';
const timeoutMs = 30_000;

const needed: Record<string, string[]> = {
  conversation_create: ['agent_id', 'datapack_id', 'session_id', 'title'],
  memory_add: ['text', 'conversation_id', 'agent_id', 'datapack_id', 'metadata'],
  memory_get_all: ['conversation_id', 'agent_id', 'datapack_id', 'promoted', 'page', 'page_size'],
  memory_promote: ['conversation_id', 'memory_ids', 'agent_id', 'datapack_id'],
  knowledgebase_search: ['query', 'conversation_id', 'datapack_id', 'agent_id', 'limit'],
  conversation_add_message: ['conversation_id', 'input', 'output', 'agent_id', 'reasoning', 'seed', 'datapack_id'],
  knowledgebase_upload_document: ['filename', 'size', 'content_hash', 'content_head_base64', 'conversation_id', 'datapack_id'],
  knowledgebase_document_status: ['document_key', 'conversation_id', 'datapack_id'],
  artifact_put: ['filename', 'content_base64', 'content_type', 'conversation_id', 'datapack_id', 'agent_id'],
};

export class MekoUnavailable extends Error {}

type Json = Record<string, any>;

export function checkMekoError(name: string, value: Json, isError = false, text = '') {
  if (isError || value?.isError || value?.error || value?.success === false || value?.ok === false
      || value?.status === 'error' || value?.status === 'failed') {
    const detail = value?.detail ?? value?.error?.message ?? value?.error ?? value?.message ?? value?.content?.[0]?.text ?? text;
    throw new MekoUnavailable(`${name} failed: ${String(detail || 'Meko reported an error').slice(0, 300)}`);
  }
}

// Meko may reword a memory. It must still name its receipt, or recall could not find it.
function matchesMemory(row: Json, text: string, receiptId: string, receiptHash: string) {
  if (!row?.id) {
    return false;
  }
  if (row.data === text || row.chunk_text === text) {
    return true;
  }
  if (!String(row.data ?? row.chunk_text).includes(receiptId)) {
    return false;
  }
  let metadata = row.metadata;
  if (typeof metadata === 'string') {
    try {
      metadata = JSON.parse(metadata);
    } catch {
      return false;
    }
  }
  return metadata?.receiptHash === receiptHash;
}

export class Meko {
  #url: string;
  #key: string;
  #datapack: string;
  #session = '';
  #ready = false;
  #nextId = 1;
  #conversation = '';

  constructor(key: string, datapack: string, url = defaultUrl) {
    this.#key = key;
    this.#datapack = datapack;
    this.#url = url;
  }

  get datapackId() {
    return this.#datapack;
  }

  static fromEnvironment() {
    const key = process.env.MEKO_API_KEY?.trim();
    const datapack = process.env.MEKO_DATAPACK_ID?.trim();
    if (!key || !datapack) {
      throw new MekoUnavailable('Set MEKO_API_KEY and MEKO_DATAPACK_ID in the environment or .env');
    }
    return new Meko(key, datapack);
  }

  async #send(body: Json): Promise<Json> {
    const headers: Record<string, string> = {
      'Authorization': `Bearer ${this.#key}`,
      'Content-Type': 'application/json',
      'Accept': 'application/json, text/event-stream',
      'User-Agent': 'proofmemory/0.1',
    };
    if (this.#session) {
      headers['Mcp-Session-Id'] = this.#session;
    }
    let status: number;
    let text: string;
    let type: string;
    try {
      // Never follow a redirect. A 307 or 308 would send the request body elsewhere.
      const options = { method: 'POST', redirect: 'manual' as const, headers, body: JSON.stringify(body), signal: AbortSignal.timeout(timeoutMs) };
      const response = await fetch(this.#url, options);
      this.#session = response.headers.get('mcp-session-id') ?? this.#session;
      status = response.status;
      type = response.headers.get('content-type') ?? '';
      text = await response.text();
    } catch (error) {
      throw new MekoUnavailable(`Meko did not answer: ${(error as Error).message}`);
    }
    if (status === 401 || status === 403) {
      throw new MekoUnavailable(`Meko refused the key (HTTP ${status})`);
    }
    if (status < 200 || status > 299) {
      throw new MekoUnavailable(`Meko answered HTTP ${status}`);
    }
    if (body.id === undefined) {
      return {};
    }
    try {
      const messages = type.includes('text/event-stream') ? readEvents(text) : [JSON.parse(text)];
      const reply = messages.find(message => message.id === body.id);
      if (reply) {
        return reply;
      }
    } catch {
      // Handled below: an unreadable reply and a missing one mean the same thing.
    }
    throw new MekoUnavailable('Meko sent a reply that could not be read');
  }

  async #request(method: string, params: Json) {
    const reply = await this.#send({ jsonrpc: '2.0', id: this.#nextId++, method, params });
    if (reply.error) {
      throw new MekoUnavailable(`Meko error: ${String(reply.error.message).slice(0, 300)}`);
    }
    return reply.result as Json;
  }

  async #connect() {
    if (this.#ready) {
      return;
    }
    await this.#request('initialize', {
      protocolVersion: '2025-06-18',
      capabilities: {},
      clientInfo: { name: 'proofmemory', version: '0.1.0' },
    });
    await this.#send({ jsonrpc: '2.0', method: 'notifications/initialized' });
    this.#ready = true;
  }

  async #call(name: string, args: Json, beforeSend?: () => void): Promise<Json> {
    await this.#connect();
    beforeSend?.();
    const result = await this.#request('tools/call', { name, arguments: { ...args, datapack_id: this.#datapack, agent_id: agentId } });
    const text = result.content?.find((part: Json) => part.type === 'text')?.text ?? '';
    let value = result.structuredContent;
    if (value === undefined) {
      try {
        value = JSON.parse(text);
      } catch {
        value = { text };
      }
    }
    checkMekoError(name, value, result.isError, text);
    return value;
  }

  async #conversationId(beforeCreate?: () => void) {
    if (!this.#conversation) {
      const args = { session_id: 'proofmemory-gate', title: 'ProofMemory gate' };
      const created = await this.#call('conversation_create', args, beforeCreate);
      this.#conversation = String(created.id ?? created.conversation_id ?? '');
      if (!this.#conversation) {
        throw new MekoUnavailable('conversation_create returned no id');
      }
    }
    return this.#conversation;
  }

  // Compares what this client sends with what the server says it accepts today.
  async checkTools() {
    await this.#connect();
    const tools: Json[] = [];
    let cursor: string | undefined;
    do {
      const page = await this.#request('tools/list', cursor ? { cursor } : {});
      tools.push(...page.tools);
      cursor = page.nextCursor;
    } while (cursor);
    const problems: string[] = [];
    for (const [name, args] of Object.entries(needed)) {
      const properties = tools.find(tool => tool.name === name)?.inputSchema?.properties;
      const missing = properties ? args.filter(arg => !Object.hasOwn(properties, arg)) : ['the tool itself'];
      if (missing.length > 0) {
        problems.push(`${name} is missing ${missing.join(', ')}`);
      }
    }
    return problems;
  }

  async findMemory(text: string, receiptId: string, receiptHash: string, promoted: boolean, beforeCreate?: () => void) {
    const conversation = await this.#conversationId(beforeCreate);
    let page = 1;
    let pages = 1;
    while (page <= pages) {
      const list = await this.#call('memory_get_all', { conversation_id: conversation, promoted, page, page_size: 100 });
      const rows = promoted ? list.promoted_memories : list.memories;
      if (!Array.isArray(rows)) {
        throw new MekoUnavailable('memory_get_all returned no list of memories');
      }
      const match = rows.find((row: Json) => matchesMemory(row, text, receiptId, receiptHash));
      if (match) {
        return match as Json;
      }
      pages = Number(list.total_pages ?? 1);
      page++;
    }
    return undefined;
  }

  async addMemory(text: string, metadata: Json) {
    const conversation = await this.#conversationId();
    await this.#call('memory_add', { text, conversation_id: conversation, metadata: JSON.stringify(metadata) });
  }

  async promote(memoryId: string) {
    const conversation = await this.#conversationId();
    await this.#call('memory_promote', { conversation_id: conversation, memory_ids: [memoryId] });
  }

  async putArtifact(filename: string, content: string) {
    const conversation = await this.#conversationId();
    await this.#call('artifact_put', {
      filename,
      content_base64: Buffer.from(content).toString('base64'),
      content_type: 'application/json',
      conversation_id: conversation,
    });
  }

  // The seed makes a repeated call store the turn once.
  async addTrace(seed: string, input: string, output: string, reasoning: string) {
    const conversation = await this.#conversationId();
    await this.#call('conversation_add_message', { conversation_id: conversation, input, output, reasoning, seed });
  }

  async uploadDocument(filename: string, bytes: Buffer) {
    const conversation = await this.#conversationId();
    const ticket = await this.#call('knowledgebase_upload_document', {
      filename,
      size: bytes.length,
      content_hash: createHash('sha256').update(bytes).digest('hex'),
      content_head_base64: bytes.subarray(0, 3072).toString('base64'),
      conversation_id: conversation,
    });
    if (ticket.already_uploaded) {
      return 'already uploaded';
    }
    const form = new FormData();
    for (const [name, value] of Object.entries(ticket.fields)) {
      form.append(name, String(value));
    }
    form.append('file', new Blob([new Uint8Array(bytes)]), filename);
    const response = await fetch(ticket.url, { method: 'POST', redirect: 'manual', body: form, signal: AbortSignal.timeout(timeoutMs) });
    if (!response.ok) {
      throw new MekoUnavailable(`Uploading ${filename} failed with HTTP ${response.status}`);
    }
    for (let attempt = 0; attempt < 30; attempt++) {
      const status = await this.#call('knowledgebase_document_status', { document_key: ticket.key, conversation_id: conversation });
      if (status.state === 'completed') {
        return 'indexed';
      }
      if (['failed', 'abandoned', 'oversized'].includes(status.state)) {
        throw new MekoUnavailable(`${filename} was not indexed: ${status.message}`);
      }
      await new Promise(resolve => setTimeout(resolve, 2000));
    }
    return 'uploaded, still indexing';
  }

  async search(query: string, limit: number) {
    const conversation = await this.#conversationId();
    return this.#call('knowledgebase_search', { query, conversation_id: conversation, limit });
  }
}

function readEvents(text: string): Json[] {
  const messages: Json[] = [];
  for (const event of text.split(/\r?\n\r?\n/)) {
    const lines = event.split(/\r?\n/).filter(line => line.startsWith('data:'));
    const data = lines.map(line => line.slice(5).trimStart()).join('\n');
    if (data) {
      messages.push(JSON.parse(data));
    }
  }
  return messages;
}
