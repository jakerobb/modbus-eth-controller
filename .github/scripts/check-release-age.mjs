// Fails if a pull request adds an npm or Go dependency version that is under 3 days
// old (the minimumReleaseAge in renovate.json), or moves one to an older version.
//
// Renovate waits 3 days for the packages it updates, but not always for the ones they
// bring along: it passes the cutoff to npm, then drops it when a version already in the
// lock file is newer. When it doesn't drop it, a lock file rebuild can't see the newer
// versions we already have, and quietly goes back to older ones.
//
//     node .github/scripts/check-release-age.mjs BASE    # compares BASE with HEAD
//
// Every repo that Renovate manages has a copy of this file. Keep them the same.
import { execFileSync } from 'node:child_process';

const MIN_AGE_DAYS = 3;
const base = process.argv[2];
if (!base) throw new Error('usage: check-release-age.mjs BASE');

const git = (...args) => execFileSync('git', args, { encoding: 'utf8', maxBuffer: 1 << 28 });

const ecosystems = {
  // Links and packages bundled inside another have no release of their own.
  'package-lock.json': {
    versions: (text) =>
      Object.entries(JSON.parse(text).packages)
        .filter(([path, p]) => path.includes('node_modules/') && p.version && !p.link && !p.inBundle)
        .map(([path, p]) => `${p.name ?? path.split('node_modules/').at(-1)}@${p.version}`),
    url: (name) => `https://registry.npmjs.org/${name.replace('/', '%2F')}`,
    published: (body, version) => body.time?.[version],
  },
  // The proxy's date is the tagged commit's, the only one Go has. It wants capitals as "!" and the small letter.
  'go.mod': {
    versions: (text) =>
      [...text.matchAll(/^(?:require\s+|replace\s.*=>\s*|\s+(?:.*=>\s*)?)([^\s()]+)\s+(v\d\S*)/gm)].map(
        ([, name, version]) => `${name}@${version}`,
      ),
    url: (name, version) =>
      `https://proxy.golang.org/${`${name}/@v/${version}`.replace(/[A-Z]/g, (c) => `!${c.toLowerCase()}`)}.info`,
    published: (body) => body.Time,
  },
};

function versions(ref, file, ecosystem) {
  if (!git('ls-tree', '--name-only', ref, '--', file)) return new Set();
  return new Set(ecosystem.versions(git('show', `${ref}:${file}`)));
}

// When a version was released, or undefined if its registry doesn't say.
async function published({ ecosystem, name, version }) {
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      const response = await fetch(ecosystem.url(name, version), { signal: AbortSignal.timeout(30_000) });
      if (response.ok) return ecosystem.published(await response.json(), version);
    } catch {
      // Try again.
    }
    await new Promise((resolve) => setTimeout(resolve, 2000 * attempt));
  }
}

// Semver order. Build metadata ("+incompatible") doesn't count.
function compare(a, b) {
  const [x, y] = [a, b].map((v) => {
    const [, core, pre] = v.match(/^v?([\d.]+)(?:-([^+]*))?/);
    return { core: core.split('.').map(Number), pre: pre?.split('.') };
  });
  for (let i = 0; i < 3; i++) if (x.core[i] !== y.core[i]) return x.core[i] - y.core[i];
  if (!x.pre || !y.pre) return (x.pre ? 0 : 1) - (y.pre ? 0 : 1);
  for (let i = 0; i < Math.max(x.pre.length, y.pre.length); i++) {
    const [p, q] = [x.pre[i], y.pre[i]];
    if (p === q) continue;
    if (p === undefined || q === undefined) return p === undefined ? -1 : 1;
    const [m, n] = [p, q].map((s) => /^\d+$/.test(s));
    if (m && n) return Number(p) - Number(q);
    if (m !== n) return m ? -1 : 1;
    return p < q ? -1 : 1;
  }
  return 0;
}

// Name -> major -> the highest version of it.
function highest(labels) {
  const names = new Map();
  for (const label of labels) {
    const at = label.lastIndexOf('@');
    const [name, version] = [label.slice(0, at), label.slice(at + 1)];
    const major = version.match(/^v?(\d+)\./)?.[1];
    if (!major) continue; // Not a release: a git URL, say.
    if (!names.has(name)) names.set(name, new Map());
    const majors = names.get(name);
    if (!majors.has(major) || compare(version, majors.get(major)) > 0) majors.set(major, version);
  }
  return names;
}

// A package can be installed in several versions, so compare the highest one of each
// major. A major that disappears is only a downgrade if an older major replaces it.
function downgrades(before, after) {
  const found = [];
  const now = highest(after);
  for (const [name, was] of highest(before)) {
    const is = now.get(name);
    if (!is) continue;
    for (const [major, version] of was) {
      const top = is.get(major);
      if (top && compare(top, version) < 0) found.push({ name, from: version, to: top });
    }
    const [oldTop, newTop] = [was, is].map((m) => [...m.values()].sort(compare).at(-1));
    const major = newTop.match(/\d+/)[0];
    if (!was.has(major) && compare(newTop, oldTop) < 0) found.push({ name, from: oldTop, to: newTop });
  }
  return found;
}

const added = new Map();
let lowered = 0;
for (const file of git('ls-files').split('\n')) {
  const ecosystem = ecosystems[file.split('/').at(-1)];
  if (!ecosystem) continue;
  const before = versions(base, file, ecosystem);
  const after = versions('HEAD', file, ecosystem);
  for (const { name, from, to } of downgrades(before, after)) {
    lowered++;
    console.log(`::error file=${file}::${name} goes down from ${from} to ${to}`);
  }
  for (const v of after) {
    const at = v.lastIndexOf('@');
    if (!before.has(v)) added.set(v, { file, ecosystem, name: v.slice(0, at), version: v.slice(at + 1) });
  }
}

const cutoff = Date.now() - MIN_AGE_DAYS * 24 * 60 * 60 * 1000;
const queue = [...added];
let failures = 0;
async function worker() {
  for (let next = queue.pop(); next; next = queue.pop()) {
    const [label, dependency] = next;
    const when = await published(dependency);
    if (when && Date.parse(when) <= cutoff) continue;
    failures++;
    console.log(`::error file=${dependency.file}::${label} ${when ? `was published ${when}` : 'has no publish date'}`);
  }
}
await Promise.all(Array.from({ length: 8 }, worker));

console.log(`${added.size} new versions, ${failures} under ${MIN_AGE_DAYS} days old or of unknown age.`);
if (failures) {
  console.log('Re-run this check once they are old enough, unless Renovate has updated the PR by then.');
  process.exitCode = 1;
}
console.log(`${lowered} packages go down a version.`);
if (lowered) {
  console.log("Once the versions we have now are over 3 days old, tick the PR's rebase box to rebuild it.");
  process.exitCode = 1;
}
