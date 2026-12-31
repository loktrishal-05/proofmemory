import { spawn } from 'node:child_process';

export const agents = ['claude', 'codex'] as const;
export type Agent = typeof agents[number];
export const claudeModel = 'claude-sonnet-5-6';
export const codexModel = 'gpt-6.2-sol';
const tools = 'Read,Write,Edit,Glob,Grep';

export function command(agent: Agent, isolated = false) {
  if (agent === 'claude') {
    const allowed = isolated ? tools + ',Bash' : tools;
    return ['claude', '-p', '--model', claudeModel, '--output-format', 'json', '--strict-mcp-config',
      '--setting-sources', '', '--disable-slash-commands', '--no-session-persistence',
      '--tools', allowed, '--allowedTools', allowed];
  }
  // The outer Linux jail must allow brief writes inside .git, which workspace-write protects.
  const sandbox = isolated ? ['-s', 'danger-full-access'] : ['-s', 'workspace-write', '-c', 'windows.sandbox=unelevated'];
  return ['codex', 'exec', '--json', '--ephemeral', '--ignore-user-config', ...sandbox,
    '-c', 'model=' + codexModel, '-c', 'model_reasoning_effort=low', '-'];
}

// Legacy rounds use a shell for Windows command shims. Only constant arguments go here.
function shellCommand(agent: Agent) {
  return command(agent).map(word => word || '""').join(' ');
}

export const commands = { claude: shellCommand('claude'), codex: shellCommand('codex') };

export type ProcessResult = {
  code: number | null;
  output: string;
  stderr: string;
  timedOut: boolean;
  seconds: number;
};

export function start(command: string | string[], cwd: string, input: string, env = process.env, limitMs = 240_000) {
  return new Promise<ProcessResult>(resolve => {
    const began = performance.now();
    const shell = typeof command === 'string';
    const [file, ...args] = shell ? [command] : command;
    const child = spawn(file!, args, { cwd, env, shell, windowsHide: true });
    let output = '';
    let stderr = '';
    let timedOut = false;
    child.stdout.setEncoding('utf8').on('data', chunk => {
      output += chunk;
    });
    child.stderr.setEncoding('utf8').on('data', chunk => {
      stderr += chunk;
    });
    child.on('error', error => {
      stderr += error.message;
    });
    child.stdin.on('error', error => {
      stderr += error.message;
    });
    const timer = setTimeout(() => {
      timedOut = true;
      if (process.platform === 'win32') {
        spawn('taskkill', ['/pid', String(child.pid), '/t', '/f'], { windowsHide: true });
      } else {
        child.kill('SIGKILL');
      }
    }, limitMs);
    child.on('close', code => {
      clearTimeout(timer);
      resolve({ code, output, stderr, timedOut, seconds: (performance.now() - began) / 1000 });
    });
    child.stdin.end(input);
  });
}

export function events(output: string) {
  return output.split('\n').flatMap(line => {
    try {
      return [JSON.parse(line)];
    } catch {
      return [];
    }
  });
}

function tokens(value: unknown) {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : null;
}

export function usage(agent: Agent, output: string): [number | null, number | null] {
  try {
    if (agent === 'claude') {
      const used = JSON.parse(output).usage;
      const inputs = [used.input_tokens, used.cache_read_input_tokens, used.cache_creation_input_tokens].map(tokens);
      const total = inputs.every(value => value !== null) ? inputs.reduce((sum, value) => sum + value, 0) : null;
      return [tokens(total), tokens(used.output_tokens)];
    }
    const used = events(output).findLast(event => event?.type === 'turn.completed').usage;
    return [tokens(used.input_tokens), tokens(used.output_tokens)];
  } catch {
    return [null, null];
  }
}
