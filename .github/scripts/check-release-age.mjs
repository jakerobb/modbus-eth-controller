// Fails if a pull request adds an npm or Go dependency version that is under 3 days
// old (the minimumReleaseAge in renovate.json). Renovate waits that long for the
// packages it updates, but not always for the ones they bring along: it passes the
// cutoff to npm, then drops it when a version already in the lock file is newer.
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

const added = new Map();
for (const file of git('ls-files').split('\n')) {
  const ecosystem = ecosystems[file.split('/').at(-1)];
  if (!ecosystem) continue;
  const before = versions(base, file, ecosystem);
  for (const v of versions('HEAD', file, ecosystem)) {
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
