// Writes web/public/third-party-notices.txt: the licences of everything third-party that is part of the
// binary or of the web app inside it. The file is embedded with the web app, so it ships with the binary and
// is served at /third-party-notices.txt. Run it with `make notices` after a dependency change.
//
// It stops when a component's own licence file is missing, is not of a permissive kind listed below, or
// names a copyleft or non-commercial licence: such a case needs a person, not a script.
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const web = join(root, 'web');
const output = join(web, 'public', 'third-party-notices.txt');
const platforms = ['linux/amd64', 'linux/arm64', 'darwin/amd64', 'darwin/arm64', 'windows/amd64'];
// Permissive licences that go together with the MIT licence of this project.
const accepted = /Permission is hereby granted, free of charge|Redistribution and use in source and binary|Apache License|Permission to use, copy, modify/;
const licenceFile = /^(licen[cs]e|copying|notice|patents)(?!-logo)/i;
// The component's own licence, as opposed to notices and the licences of single parts.
const primaryFile = /^(licen[cs]e|copying)(\.(md|txt))?$/i;
const refused = /GNU (AFFERO |LESSER |LIBRARY )?GENERAL PUBLIC|Mozilla Public License|Non-?Commercial|Commons Clause|Server Side Public/i;
// Vite's licence file goes on with those of its build-time dependencies, which do not ship.
const own = (text) => text.split('\n# Licenses of bundled dependencies')[0].replace(/\r\n/g, '\n').trim();

const run = (command, args, options) => execFileSync(command, args, { encoding: 'utf8', maxBuffer: 64 << 20, ...options });

function texts(name, dir) {
  const files = readdirSync(dir, { withFileTypes: true })
    .filter((e) => e.isFile() && licenceFile.test(e.name))
    .map((e) => e.name)
    .sort();
  const found = files.map((file) => ({ file, text: own(readFileSync(join(dir, file), 'utf8')) }));
  const primary = found.filter((f) => primaryFile.test(f.file));
  if (!primary.length || !primary.every((f) => accepted.test(f.text) && !refused.test(f.text))) {
    throw new Error(`${name}: the licence in ${dir} is missing or not of an accepted kind`);
  }
  return found;
}

function goComponents() {
  const modules = new Map();
  for (const platform of platforms) {
    const [GOOS, GOARCH] = platform.split('/');
    const list = run('go', ['list', '-deps', '-f', '{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}', './cmd/audiobook'], {
      cwd: root,
      env: { ...process.env, GOOS, GOARCH, CGO_ENABLED: '0' },
    });
    for (const line of list.split('\n').filter(Boolean)) {
      const [path, version, dir] = line.split('\t');
      modules.set(path, { name: `${path} ${version}`, dir });
    }
  }
  const goroot = run('go', ['env', 'GOROOT'], { cwd: root }).trim();
  // Homebrew keeps the licence beside GOROOT, not in it.
  const goDir = [goroot, dirname(goroot)].find((dir) => readdirSync(dir).includes('LICENSE'));
  if (!goDir) throw new Error(`no Go LICENSE in ${goroot}`);
  return [{ name: 'Go standard library and runtime', dir: goDir }, ...[...modules.keys()].sort().map((k) => modules.get(k))];
}

// The packages inside the web app are read from the source maps of a build. Two ship without appearing
// there: Tailwind (its base styles are in the CSS) and Vite (small helpers in the JavaScript).
function webComponents() {
  const out = mkdtempSync(join(tmpdir(), 'audiobook-notices-'));
  const dirs = new Set(['tailwindcss', 'vite'].map((name) => realpathSync(join(web, 'node_modules', name))));
  try {
    run(join(web, 'node_modules', '.bin', 'vite'), ['build', '--sourcemap', '--outDir', out, '--emptyOutDir'], { cwd: web, stdio: 'pipe' });
    const assets = join(out, 'assets');
    for (const file of readdirSync(assets).filter((f) => f.endsWith('.map'))) {
      for (const source of JSON.parse(readFileSync(join(assets, file), 'utf8')).sources) {
        const match = resolve(assets, source).match(/^(.*\/node_modules\/(?:@[^/]+\/)?[^/]+)\//);
        if (!match) continue;
        // The path is relative to where the file would be in web/dist, so only its tail is used.
        const tail = match[1].slice(match[1].indexOf('/node_modules/') + 1);
        dirs.add(realpathSync(join(web, tail)));
      }
    }
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
  return [...dirs]
    .map((dir) => {
      const { name, version } = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'));
      return { name: `${name} ${version}`, dir };
    })
    .sort((a, b) => (a.name < b.name ? -1 : 1));
}

function section(title, components) {
  // Components whose files are byte for byte the same are listed together.
  const groups = new Map();
  for (const component of components) {
    const body = texts(component.name, component.dir)
      .map(({ file, text }) => `--- ${file} ---\n\n${text}\n`)
      .join('\n');
    groups.set(body, [...(groups.get(body) ?? []), component.name]);
  }
  const rule = '='.repeat(100);
  return `${rule}\n${title}\n${rule}\n\n` + [...groups].map(([body, names]) => `${'-'.repeat(100)}\n${names.join('\n')}\n${'-'.repeat(100)}\n\n${body}`).join('\n');
}

const dataNoticePath = join(root, 'internal', 'spellcheck', 'data', 'NOTICE.txt');
const dataSection = [
  '='.repeat(100),
  'Data',
  '='.repeat(100),
  '',
  readFileSync(dataNoticePath, 'utf8').replace(/\r\n/g, '\n').trim(),
  '',
].join('\n');

const notices = [
  'Third-party notices for Audiobook (https://github.com/safari3308/audiobook).\n' +
    'Audiobook itself is under the MIT licence. The components below are part of its binary or web app and\n' +
    'keep their own licences. Generated by scripts/third-party-notices.mjs; do not edit.\n',
  section('Go', goComponents()),
  section('Web app', webComponents()),
  dataSection,
].join('\n');
writeFileSync(output, notices);
console.log(`wrote ${output}`);
