import { readFileSync } from 'node:fs';
import { addNote, checkBrief, closeNote, setGoal, showBrief } from '../../src/brief.ts';
import { packRecall, serializeRecall } from '../../src/context.ts';
import { submit } from '../../src/gate.ts';
import { checkHandoff, createHandoff } from '../../src/handoff.ts';
import { checkMekoError, Meko } from '../../src/meko.ts';
import { memoryText, publication, recall, recallDecisions, review, revoke, share } from '../../src/memory.ts';
import { startFakeMeko } from './capture-fake-meko.ts';

const request = JSON.parse(readFileSync(process.argv[2], 'utf8'));
if (Object.hasOwn(request, 'searchAnswer')) {
  Meko.fromEnvironment = () => ({ search: async () => request.searchAnswer });
}
if (request.at) {
  const RealDate = Date;
  globalThis.Date = class extends RealDate {
    constructor(...args) {
      super(...(args.length ? args : [request.at]));
    }
  };
}
if (request.env) {
  for (const [key, value] of Object.entries(request.env)) {
    if (value === null) {
      delete process.env[key];
    } else {
      process.env[key] = value;
    }
  }
}

function seedFake(state, init) {
  if (!init) {
    return;
  }
  if (init.private) state.private = structuredClone(init.private);
  if (init.promoted) state.promoted = structuredClone(init.promoted);
  if (init.files) state.files = structuredClone(init.files);
  if (init.schemas) state.schemas = structuredClone(init.schemas);
  if (init.loseReplyOf) state.loseReplyOf = init.loseReplyOf;
}

function snapshotFake(state) {
  return {
    calls: state.calls,
    requests: state.requests,
    private: state.private,
    promoted: state.promoted,
    files: state.files,
  };
}

function attachHook(state, repo, id, hook) {
  if (!hook) {
    return;
  }
  state.afterCall = name => {
    if (name === hook.afterCall && hook.action === 'revoke') {
      revoke(repo, id, hook.reason);
    }
  };
}

const { command, repo } = request;
globalThis.fetch = async (input, options) => {
  const fixture = request.httpCase;
  if (!fixture || input !== request.url) {
    throw new Error('Unexpected outbound request');
  }
  if (fixture.status) {
    return new Response(fixture.body, {status: fixture.status, headers: {
      'content-type': fixture.ctype ?? 'application/json',
      ...(fixture.location ? { location: fixture.location } : {}),
    }});
  }
  const message = JSON.parse(options.body);
  if (message.id === undefined) {
    return new Response(null, {status: 202});
  }
  let result = '{"structuredContent":{"id":"c"}}';
  if (message.params?.name === 'knowledgebase_search') {
    result = `{"content":${fixture.content},"structuredContent":{"results":[]}}`;
  }
  if (message.params?.name === 'memory_get_all') {
    const value = message.params.arguments.page > 1
      ? '{"error":"page unavailable"}'
      : `{"promoted_memories":[],"total_pages":${fixture.pages}}`;
    result = `{"structuredContent":${value}}`;
  }
  const body = `${fixture.prefix ?? ''}{"id":${message.id},"result":${result}}`;
  return new Response(new TextEncoder().encode(body), {headers: {'content-type':'application/json'}});
};
try {
  let result;
  switch (command) {
    case 'submit':
      result = await submit(repo, request.decision);
      break;
    case 'check-meko-error':
      checkMekoError(request.name, request.value, request.isError, request.text);
      result = null;
      break;
    case 'meko-from-env':
      Meko.fromEnvironment();
      result = { ok: true };
      break;
    case 'meko-check-tools': {
      const fake = await startFakeMeko();
      try {
        seedFake(fake.state, request.fake);
        const problems = await fake.connect(request.key ?? 'test-key').checkTools();
        result = { problems, state: snapshotFake(fake.state) };
      } finally {
        fake.stop();
      }
      break;
    }
    case 'meko-url-search': {
      const client = new Meko(request.key ?? 'test-key', request.datapack ?? 'd1', request.url);
      result = await client.search(request.query, request.limit);
      break;
    }
    case 'meko-url-find': {
      const client = new Meko('test-key', 'd1', request.url);
      result = await client.findMemory('example', 'id', 'hash', true);
      break;
    }
    case 'meko-find-memory': {
      const fake = await startFakeMeko();
      try {
        seedFake(fake.state, request.fake);
        const found = await fake.connect().findMemory(request.text, request.receiptId, request.receiptHash, request.promoted);
        result = { found: found ?? null, state: snapshotFake(fake.state) };
      } finally {
        fake.stop();
      }
      break;
    }
    case 'meko-upload-and-search': {
      const fake = await startFakeMeko();
      try {
        seedFake(fake.state, request.fake);
        const client = fake.connect();
        const bytes = Buffer.from(request.content, 'utf8');
        const first = await client.uploadDocument(request.filename, bytes);
        const second = await client.uploadDocument(request.filename, bytes);
        const search = await client.search(request.query, request.limit);
        result = { first, second, search, state: snapshotFake(fake.state) };
      } finally {
        fake.stop();
      }
      break;
    }
    case 'pack-recall': {
      const options = {
        brief: request.options.brief,
        explain: request.options.hasExplain ? request.options.explain : undefined,
        maxBytes: request.options.hasMaxBytes ? request.options.maxBytes : undefined,
        maxResponseBytes: request.options.hasMaxResponseBytes ? request.options.maxResponseBytes : undefined,
        limit: request.options.hasLimit ? request.options.limit : undefined,
      };
      const packed = packRecall(request.diagnostics, request.eligible, request.standards, request.withheld, options);
      result = { answer: packed, serialized: serializeRecall(packed) };
      break;
    }
    case 'memory-text':
      result = memoryText(request.receipt);
      break;
    case 'publication':
      result = publication(
        repo,
        request.id,
        request.hasDatapackId ? request.datapackId : null,
        request.hasMemoryId ? request.memoryId : undefined,
      );
      break;
    case 'share': {
      const fake = await startFakeMeko();
      try {
        seedFake(fake.state, request.fake);
        attachHook(fake.state, repo, request.id, request.hook);
        const client = fake.connect();
        if (request.spoofPromote) {
          client.promote = async () => {
            fake.state.promoted.push({ id: 'other', data: `Mentioned [${request.id}]` });
          };
        }
        const reader = async plan => {
          if (request.changeDestination) Object.defineProperty(client, 'datapackId', { value: 'changed' });
          if (request.confirm === 'match') return `${request.id} ${plan.digest}`;
          if (request.confirm === 'undefined') return undefined;
          return request.confirm;
        };
        const out = await share(repo, request.id, client, reader);
        result = { out, state: snapshotFake(fake.state) };
      } catch (err) {
        result = { error: { kind: err.constructor.name, message: err.message }, state: snapshotFake(fake.state) };
      } finally {
        fake.stop();
      }
      break;
    }
    case 'share-report': {
      const reader = async plan => {
        if (request.confirm === 'match') return `${request.id} ${plan.digest}`;
        if (request.confirm === 'undefined') return undefined;
        return request.confirm;
      };
      result = await share(repo, request.id, request.report, reader);
      break;
    }
    case 'recall': {
      const opts = {
        paths: request.paths,
        brief: request.brief,
        explain: request.hasExplain ? request.explain : undefined,
        maxBytes: request.hasMaxBytes ? request.maxBytes : undefined,
        maxResponseBytes: request.hasMaxResponseBytes ? request.maxResponseBytes : undefined,
        limit: request.hasLimit ? request.limit : undefined,
      };
      result = await recall(repo, request.answer, request.ref, opts);
      break;
    }
    case 'recall-decisions': {
      const req = {
        query: request.hasQuery ? request.query : undefined,
        mekoAnswer: request.hasMekoAnswer ? request.mekoAnswer : undefined,
        ref: request.hasRef ? request.ref : undefined,
        paths: request.paths,
        brief: request.brief,
        explain: request.hasExplain ? request.explain : undefined,
        maxBytes: request.hasMaxBytes ? request.maxBytes : undefined,
        maxResponseBytes: request.hasMaxResponseBytes ? request.maxResponseBytes : undefined,
      };
      if (request.useFake) {
        const fake = await startFakeMeko();
        const original = Meko.fromEnvironment;
        try {
          seedFake(fake.state, request.fake);
          Meko.fromEnvironment = () => fake.connect();
          const answer = await recallDecisions(repo, req);
          result = { answer, state: snapshotFake(fake.state) };
        } finally {
          Meko.fromEnvironment = original;
          fake.stop();
        }
      } else {
        result = await recallDecisions(repo, req);
      }
      break;
    }
    case 'review':
      result = await review(repo, request.base, request.head, Boolean(request.strict));
      break;
    case 'revoke':
      result = revoke(repo, request.id, request.reason);
      break;
    case 'handoff-create': {
      const query = request.hasQuery ? request.query : undefined;
      if (request.useFake) {
        const fake = await startFakeMeko();
        const original = Meko.fromEnvironment;
        try {
          seedFake(fake.state, request.fake);
          Meko.fromEnvironment = () => fake.connect();
          const assignments = await createHandoff(repo, request.input, request.base, query);
          result = { assignments, state: snapshotFake(fake.state) };
        } finally {
          Meko.fromEnvironment = original;
          fake.stop();
        }
      } else {
        result = await createHandoff(repo, request.input, request.base, query);
      }
      break;
    }
    case 'handoff-check':
      result = await checkHandoff(repo, request.input, request.results, request.heads, request.base, request.resolutions ?? []);
      break;
    case 'brief-goal':
      result = await setGoal(repo, request.text, request.paths, Boolean(request.replace));
      break;
    case 'brief-add':
      result = await addNote(repo, request.kind, request.text, request.agent);
      break;
    case 'brief-close':
      result = await closeNote(repo, request.id, request.agent);
      break;
    case 'brief-show':
      result = await showBrief(repo, request.hasMaxBytes ? request.maxBytes : undefined);
      break;
    case 'brief-check':
      result = await checkBrief(repo);
      break;
    default:
      throw new Error(`Unknown slice3 bridge command: ${command}`);
  }
  process.stdout.write(JSON.stringify({ result }));
} catch (err) {
  process.stdout.write(JSON.stringify({ kind: err.constructor.name, message: err.message }));
}
