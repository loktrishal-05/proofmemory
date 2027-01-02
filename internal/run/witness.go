package run

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
)

// ObserveExecution runs the proof with a load hook that marks completed module evaluation.
func ObserveExecution(dir string, files, sources []string, seed int) (TestRun, bool) {
	paths, _ := json.Marshal(sources)
	marker := "proofmemory-executed-" + rand.Text()
	preload := `
import { registerHooks } from 'node:module';
import { readFileSync } from 'node:fs';
import { relative, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
const paths = new Set(` + string(paths) + `);
const key = ` + strconv.Quote(marker) + `;
const write = process.stderr.write.bind(process.stderr);
Object.defineProperty(globalThis, key, { value: () => write(key + '\n') });
registerHooks({
  load(url, context, nextLoad) {
    const loaded = nextLoad(url, context);
    if (!url.startsWith('file:') || !['module', 'commonjs'].includes(loaded.format)) {
      return loaded;
    }
    const file = fileURLToPath(url);
    if (!paths.has(relative(process.cwd(), file).split(sep).join('/'))) {
      return loaded;
    }
    const source = loaded.source ?? readFileSync(file, 'utf8');
    const text = typeof source === 'string' ? source : Buffer.from(source).toString('utf8');
    return { ...loaded, source: text + '\n;globalThis[' + JSON.stringify(key) + ']();\n' };
  }
});
`
	option := "--import=data:text/javascript;base64," + base64.StdEncoding.EncodeToString([]byte(preload))
	result, stderr := runTestsSeed(dir, files, strconv.Itoa(seed), []string{option})
	return result, strings.Contains("\n"+stderr, "\n"+marker+"\n")
}
