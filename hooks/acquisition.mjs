import { realpathSync } from 'node:fs';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { runHookFromStdin } from '../skills/ccneed/scripts/acquisition.mjs';

export { renderPlan, handleHook } from '../skills/ccneed/scripts/acquisition.mjs';

function isDirectEntry() {
  if (!process.argv[1]) return false;
  if (import.meta.url === pathToFileURL(process.argv[1]).href) return true;
  try {
    return realpathSync(fileURLToPath(import.meta.url)) === realpathSync(process.argv[1]);
  } catch {
    return false;
  }
}

if (isDirectEntry()) {
  const hostIndex = process.argv.indexOf('--host');
  await runHookFromStdin(hostIndex < 0 ? '' : process.argv[hostIndex + 1]);
}
