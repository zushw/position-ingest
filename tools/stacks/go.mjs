/**
 * The Go stack: what the core hooks cannot know without knowing `go test` and `go.mod`. The harness
 * has no pack for Go, so this one belongs to this project. It imports nothing, like the others.
 */

const vParts = (v) => v.replace(/^v/, '').split(/[.+-]/).slice(0, 3).map(Number);
const byVersion = (a, b) => vParts(a).reduce((d, n, i) => d || n - vParts(b)[i], 0);

/** The module proxy answers 404 or 410 for a module nobody ever published. */
async function lookupModule(name) {
  if (!/^[\w.~-]+(\/[\w.~-]+)*$/.test(name)) return { unknown: 'its name is not literal' };
  // the proxy spells an upper-case letter as `!` and the lower-case one
  const base = `https://proxy.golang.org/${name.replace(/[A-Z]/g, (c) => `!${c.toLowerCase()}`)}`;
  const get = (url) => fetch(url, { signal: AbortSignal.timeout(6000) });
  const res = await get(`${base}/@v/list`);
  if (res.status === 404 || res.status === 410) return { exists: false };
  if (!res.ok) return { unknown: `the proxy answered ${res.status}` };
  const first = (await res.text()).split('\n').filter(Boolean).sort(byVersion)[0];
  // no release: `@latest` dates the last commit, which says nothing about the module's age
  if (!first) return { exists: true };
  const info = await get(`${base}/@v/${first}.info`);
  return { exists: true, created: info.ok ? (await info.json()).Time : null };
}

/** What a go.mod requires, and what it replaces with something of its own. */
function readGoMod(text) {
  const names = new Set();
  const replaced = new Set();
  let block = null;
  for (const raw of String(text).split('\n')) {
    let line = raw.replace(/\/\/.*$/, '').trim();
    if (line === ')') block = null;
    const open = line.match(/^(\w+)\s*\($/);
    if (open) block = open[1];
    if (!line || line === ')' || open) continue;
    const single = line.match(/^(require|replace|tool)\s+(.+)$/);
    const kind = block || single?.[1];
    if (!block && single) line = single[2];
    const name = line.split(/\s+/)[0].replaceAll('"', '');
    if (kind === 'require') names.add(name);
    if (kind === 'replace') replaced.add(name);
  }
  return { names, elsewhere: (name) => replaced.has(name) };
}

export default {
  // `go test` is in the core's pattern; this is the container that runs it with the race detector
  testCommands: ['\\bcompose( [^ ]+)* run( [^ ]+)* test(?![^ ])'],
  testRunners: ['docker'],
  skipsTests(tool, words) {
    if (tool !== 'go' && !words.includes('go')) return false;
    return words.some((x, i) => {
      const value = x.includes('=') ? x.slice(x.indexOf('=') + 1) : words[i + 1];
      if (/^-{1,2}(c|n|list)(=|$)/.test(x)) return true; // builds, prints or lists, and runs nothing
      return /^-{1,2}(test\.)?run(=|$)/.test(x) && /^['"]?(\^\$|XXX|NONE)['"]?$/i.test(value ?? '');
    });
  },
  weakening: {
    assert: [/\b(t|b|f|tb)\.(Error|Fatal)f?\s*\(/g, /\b(t|b|f|tb)\.Fail(Now)?\s*\(/g],
    case: [/\bt\.Run\s*\(/g, /\bfunc\s+(Fuzz|Example)\w*/g],
    skip: [/\b(b|f|tb)\.Skip(Now|f)?\s*\(/g, /^\/\/go:build\s+ignore\b/gm],
  },
  registries: { go: lookupModule },
  manifests: [{ file: /^go\.mod$/, ecosystem: 'go', read: readGoMod }],
};
