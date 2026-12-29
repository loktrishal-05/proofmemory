// Preload only in the dry-run test. Block the shell used to start either agent
// and count the local clones independently of the runner's plan.
import { ChildProcess } from 'node:child_process';

let clones = 0;
const spawn = ChildProcess.prototype.spawn;
ChildProcess.prototype.spawn = function (options) {
  if (options.file !== 'git' && options.file !== process.execPath) {
    throw new Error(`Unexpected dry-run command: ${options.file}`);
  }
  if (options.file === 'git' && options.args.includes('clone')) clones++;
  return spawn.call(this, options);
};
process.on('exit', () => console.log(`Clones built: ${clones}`));
