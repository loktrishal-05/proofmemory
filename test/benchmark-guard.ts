// Preload only in the dry-run test. Block the shell used to start either agent, and any clone for a job.
import { ChildProcess } from 'node:child_process';

const spawn = ChildProcess.prototype.spawn;
ChildProcess.prototype.spawn = function (options) {
  if (options.file !== 'git' && options.file !== process.execPath) {
    throw new Error(`Unexpected dry-run command: ${options.file}`);
  }
  if (options.file === 'git' && options.args.includes('clone')) {
    throw new Error('A dry run must not clone for a job');
  }
  return spawn.call(this, options);
};
