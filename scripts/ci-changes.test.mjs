// @ts-check
// Run with `bun test scripts/ci-changes.test.mjs`.
import { describe, expect, test } from 'bun:test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { ALLOWED_SYMLINKS, changedFiles, checkSymlinks, classify, decide, detect, detectWithGit, RunAll, full, GATED, globToRegExp, pushFiles, RULES, verdict } from './ci-changes.mjs';

/** @param {string[]} files */
const jobsFor = (files) => [...decide(files).jobs].sort();

describe('globToRegExp', () => {
	test.each([
		['**/*.proto', 'a.proto', true],
		['**/*.proto', 'proto/wb/v1/vm.proto', true],
		['**/*.proto', 'vm.proto.txt', false],
		['docs/**', 'docs/spec/S01.md', true],
		['docs/**', 'docs-old/a', false],
		['cspell*', 'cspell.json', true],
		['cspell*', 'packages/cspell.json', false],
		['.mise.toml', '_mise.toml', false],
		['.github/labels*.yml', '.github/labels-areas.yml', true],
	])('%s on %s is %p', (glob, file, want) => {
		expect(globToRegExp(glob).test(file)).toBe(want);
	});
});

describe('decide', () => {
	test.each([
		['a docs-only change runs only the docs site', ['docs/spec/S03-requirements.md', 'README.md'], ['docs']],
		['a Go-only change runs Go and only the bundle steps of Swift', ['packages/wraithbox-go/internal/x/x.go'], ['bundle', 'go', 'vuln']],
		['a daemon package runs the bundle steps', ['packages/wraithbox-go/internal/hostd/datadisk/disk.go'], ['bundle', 'go', 'vuln']],
		['a Go test file runs the bundle steps', ['packages/wraithbox-go/internal/netd/dns_test.go'], ['bundle', 'go', 'vuln']],
		['the Go lint settings do not run Swift', ['.golangci.yml'], ['go']],
		['a Swift-only change does not run Go', ['packages/wraithbox-swift/Sources/A.swift'], ['bundle', 'swift']],
		['the Swift lockfile runs the scan', ['packages/wraithbox-swift/Package.resolved'], ['bundle', 'swift', 'vuln']],
		['the docs lockfile runs the docs site and the scan', ['packages/wraithbox-doc/bun.lock'], ['docs', 'vuln']],
		['the scan ignore list runs only the scan', ['osv-scanner.toml'], ['vuln']],
		['a Go dependency change runs the scan', ['go.work.sum'], ['bundle', 'go', 'swift', 'vuln']],
		['a proto change runs both sides', ['proto/wb/v1/vm.proto'], ['bundle', 'go', 'swift']],
		['the release number runs both sides', ['VERSION'], ['bundle', 'go', 'swift']],
		['the stamping tool runs both sides', ['packages/wraithbox-go/internal/tools/buildversion/main.go'], ['bundle', 'go', 'swift', 'vuln']],
		['the version package runs both sides', ['packages/wraithbox-go/internal/version/version.go'], ['bundle', 'go', 'swift', 'vuln']],
		['the Go module runs both sides', ['packages/wraithbox-go/go.mod'], ['bundle', 'go', 'swift', 'vuln']],
		['the Go workspace runs both sides', ['go.work'], ['bundle', 'go', 'swift', 'vuln']],
		['a Go program runs Go and only the bundle steps of Swift', ['packages/wraithbox-go/cmd/wb/main.go'], ['bundle', 'go', 'vuln']],
		['the bundle layout and check run Go and the bundle steps', ['packages/wraithbox-go/internal/appbundle/check.go'], ['bundle', 'go', 'vuln']],
		['a Go program and a Swift file run all of Swift', ['packages/wraithbox-go/cmd/wb/main.go', 'packages/wraithbox-swift/Package.swift'], ['bundle', 'go', 'swift', 'vuln']],
		['the bundle script runs everything', ['scripts/app-bundle.sh'], ['actions', 'bundle', 'docs', 'go', 'scripts', 'swift', 'vuln']],
		['the Go sources run the scan, which reads reachability', ['packages/wraithbox-go/internal/x/x.go'], ['bundle', 'go', 'vuln']],
		['a harness change runs nothing filtered', ['.claude/settings.json'], []],
		['an agent file is Markdown', ['.claude/agents/builder.md'], ['docs']],
		['Go and docs together', ['.golangci.yml', 'docs/a.md'], ['docs', 'go']],
	])('%s', (_name, files, want) => {
		expect(jobsFor(files)).toEqual(want);
	});

	test.each([
		'.mise.toml',
		'mise.lock',
		'.github/workflows/ci.yml',
		'.github/workflows/deploy.yml',
		'.github/actions/x/action.yml',
		'renovate.json',
		'scripts/ci-changes.mjs',
		// No rule: fail closed.
		'LICENSE',
		'.gitattributes',
		'packages/wraithbox-dotnet/A.cs',
		'spikes/vm.entitlements',
	])('%s runs every job', (file) => {
		expect(jobsFor([file])).toEqual(['actions', 'bundle', 'docs', 'go', 'scripts', 'swift', 'vuln']);
	});

	test('only a workflow, renovate.json, a tool pin or a script runs the actions job', () => {
		const rules = RULES.filter((rule) => rule.jobs.includes('actions')).map((rule) => rule.glob);
		expect(rules).toEqual(['.mise.toml', 'mise.lock', '.github/workflows/**', '.github/actions/**', 'renovate.json', 'scripts/**']);
		expect(jobsFor(['docs/a.md', 'packages/wraithbox-go/a.go', 'packages/wraithbox-swift/Package.swift'])).not.toContain('actions');
	});

	test('only a script, a workflow, a tool pin or an unmatched path runs the scripts job', () => {
		const rules = RULES.filter((rule) => rule.jobs.includes('scripts')).map((rule) => rule.glob);
		expect(rules).toEqual(['.mise.toml', 'mise.lock', '.github/workflows/**', '.github/actions/**', 'renovate.json', 'scripts/**']);
		expect(jobsFor(['scripts/spike-clean.mjs'])).toContain('scripts');
		expect(jobsFor(['docs/a.md', 'packages/wraithbox-go/a.go', 'packages/wraithbox-swift/Package.swift'])).not.toContain('scripts');
	});

	test('an empty diff runs every job', () => {
		expect(jobsFor([])).toEqual(['actions', 'bundle', 'docs', 'go', 'scripts', 'swift', 'vuln']);
	});

	test('every rule for a file of the Go module runs the bundle steps', () => {
		const missing = RULES.filter((rule) => rule.glob.startsWith('packages/wraithbox-go/') && !rule.jobs.includes('bundle')).map((rule) => rule.glob);
		expect(missing).toEqual([]);
	});

	test('every rule that runs the Swift steps runs the bundle steps too', () => {
		const missing = RULES.filter((rule) => rule.jobs.includes('swift') && !rule.jobs.includes('bundle')).map((rule) => rule.glob);
		expect(missing).toEqual([]);
	});

	test('the log names the file and the rule', () => {
		expect(decide(['.golangci.yml']).log).toEqual(['.golangci.yml: go (.golangci.yml)']);
		expect(decide(['.claude/settings.json']).log).toEqual(['.claude/settings.json: none (.claude/**)']);
		expect(classify('LICENSE').rules).toEqual(['no rule matches: every job']);
	});
});

describe('the vuln rules and vuln:osv', () => {
	const mise = Bun.TOML.parse(fs.readFileSync(path.join(import.meta.dir, '../.mise.toml'), 'utf8'));
	const run = /** @type {string} */ (mise.tasks['vuln:osv'].run);
	const patterns = /patterns="([^"]+)"/.exec(run)?.[1].split(' ') ?? [];

	test('the task lists lockfile patterns', () => {
		expect(patterns.length).toBeGreaterThan(0);
	});

	test.each(patterns)('a tracked file matching %s runs the scan, wherever it is', (pattern) => {
		for (const dir of ['', 'docs/', '.claude/tools/', 'packages/wraithbox-swift/', 'a/b/c/']) {
			for (const stem of ['', 'x-']) {
				const file = `${dir}${pattern.replace('*', stem)}`;
				expect(jobsFor([file])).toContain('vuln');
			}
		}
	});
});

describe('symbolic links', () => {
	const zero = (/** @type {number} */ n) => String(n).padStart(40, '0');

	/**
	 * A stand-in for git. `links` are the tracked links at HEAD, and `raw`
	 * the entries of `git diff --raw -z`.
	 * @param {{links?: Record<string, string>, raw?: string[], fail?: boolean, extra?: string[]}} state
	 */
	const stubGit =
		({ links = {}, raw = [], fail = false, extra = /** @type {string[]} */ ([]) } = {}) =>
		(/** @type {string[]} */ ...args) => {
			if (fail) throw new Error('git failed');
			const ids = Object.keys(links);
			if (args[0] === 'ls-tree') {
				const entries = [...ids.map((link, i) => `120000 blob ${zero(i + 1)}\t${link}`), `100644 blob ${'f'.repeat(40)}\tREADME.md`, ...extra];
				return `${entries.join('\0')}\0`;
			}
			if (args[0] === 'cat-file') return links[ids[Number(args[2]) - 1]];
			if (args[0] === 'diff') return raw.length ? `${raw.join('\0')}\0` : '';
			throw new Error(`unexpected ${args.join(' ')}`);
		};

	const base = 'a'.repeat(40);

	test('the allowed links are the ones the repository tracks, and nothing changed passes', () => {
		const git = (/** @type {string[]} */ ...args) => execFileSync('git', args, { encoding: 'utf8' });
		expect(() => checkSymlinks(git, 'HEAD')).not.toThrow();
	});

	/**
	 * What is wrong with an allowlist entry, or an empty list. The target is
	 * resolved against the link's directory.
	 * @param {string} link
	 * @param {string} target
	 * @param {string[]} tracked the tracked links
	 */
	const guard = (link, target, tracked) => {
		const resolved = path.posix.normalize(path.posix.join(path.posix.dirname(link), target));
		/** @type {string[]} */
		const problems = [];
		if (target.startsWith('/') || resolved === '..' || resolved.startsWith('../')) problems.push(`${resolved} is outside the repository`);
		if (tracked.includes(resolved)) problems.push(`${resolved} is itself a link`);
		if (classify(resolved).rules[0] === 'no rule matches: every job') problems.push(`no rule matches ${resolved}`);
		const targets = jobsFor([resolved]);
		const beyond = jobsFor([link]).filter((job) => !targets.includes(job));
		if (beyond.length) problems.push(`${link} runs ${beyond.join(', ')} beyond ${resolved}`);
		return problems;
	};

	test.each(Object.entries(ALLOWED_SYMLINKS))('the allowed link %s -> %s resolves inside the repository to a plain file the rules know, with no job beyond the target\'s', (link, target) => {
		expect(guard(link, target, Object.keys(ALLOWED_SYMLINKS))).toEqual([]);
	});

	test.each([
		['a link out of the repository', 'packages/wraithbox-go/internal/x.go', '../../../../docs/data.go', 'is outside the repository'],
		['a Go link into docs', 'packages/wraithbox-go/internal/x.go', '../../../docs/data.go', 'runs bundle, go, vuln beyond docs/data.go'],
		['a link to a link', 'a.md', 'CLAUDE.md', 'is itself a link'],
		['a target no rule matches', 'a.md', 'LICENSE', 'no rule matches LICENSE'],
	])('the guard rejects %s', (_name, link, target, problem) => {
		expect(guard(link, target, ['CLAUDE.md']).join('; ')).toContain(problem);
	});

	test('an allowed link with its target and no change passes', () => {
		expect(() => checkSymlinks(stubGit({ links: ALLOWED_SYMLINKS }), base)).not.toThrow();
	});

	test.each([
		['a link that is not allowed', { 'CLAUDE.md': 'AGENTS.md', 'packages/wraithbox-go/x.go': '../../docs/x.go' }],
		['an allowed link with another target', { 'CLAUDE.md': 'docs/other.md' }],
		['a link to a directory', { 'packages/wraithbox-go/internal/d': '../../../docs/d/' }],
		['an absolute target', { a: '/etc/passwd' }],
		['a chain', { 'CLAUDE.md': 'AGENTS.md', b: 'CLAUDE.md' }],
	])('%s throws RunAll', (_name, links) => {
		expect(() => checkSymlinks(stubGit({ links }), base)).toThrow(RunAll);
	});

	test.each([
		['added', `:000000 120000 ${zero(0)} ${zero(1)} A`],
		['deleted', `:120000 000000 ${zero(1)} ${zero(0)} D`],
		['retargeted', `:120000 120000 ${zero(1)} ${zero(2)} M`],
		['turned from a file', `:100644 120000 ${zero(1)} ${zero(2)} T`],
	])('a link %s throws RunAll', (_name, entry) => {
		expect(() => checkSymlinks(stubGit({ raw: [entry, 'CLAUDE.md'] }), base)).toThrow('CLAUDE.md changed');
	});

	test('a changed regular file passes', () => {
		expect(() => checkSymlinks(stubGit({ raw: [`:100644 100644 ${zero(1)} ${zero(2)} M`, 'AGENTS.md'] }), base)).not.toThrow();
	});

	test('a mode-120000 entry the parser can not read throws RunAll', () => {
		expect(() => checkSymlinks(stubGit({ extra: [`120000 tree ${zero(9)}\tbad`] }), base)).toThrow('cannot read the symbolic link entry');
		expect(() => checkSymlinks(stubGit({ extra: ['120000 blob xyz\tbad'] }), base)).toThrow(RunAll);
	});

	test('a 64-digit object ID is read, and a link with it is checked', () => {
		const long = 'a'.repeat(64);
		const git = (/** @type {string[]} */ ...args) => {
			if (args[0] === 'ls-tree') return `120000 blob ${long}\tCLAUDE.md\0`;
			if (args[0] === 'cat-file') return args[2] === long ? 'AGENTS.md' : '';
			return '';
		};
		expect(() => checkSymlinks(git, base)).not.toThrow();
	});

	test('a failure to list the links throws RunAll', () => {
		expect(() => checkSymlinks(stubGit({ fail: true }), base)).toThrow('cannot check the symbolic links');
	});

	describe('detectWithGit', () => {
		const sha = 'b'.repeat(40);
		/**
		 * @param {{links?: Record<string, string>, raw?: string[], fail?: boolean}} state
		 */
		const gitFor = (state) => {
			const links = stubGit(state);
			return (/** @type {string[]} */ ...args) => {
				if (args[0] === 'rev-list') return 'm p1 p2\n';
				if (args[0] === 'diff' && args.includes('--name-only')) return 'docs/a.md\0';
				if (args[0] === 'rev-parse') return `${sha}\n`;
				if (args[0] === 'cat-file' && args[1] === '-e') return '';
				return links(...args);
			};
		};
		const pr = { GITHUB_EVENT_NAME: 'pull_request' };
		const push = { GITHUB_EVENT_NAME: 'push', PUSH_BEFORE: base, GITHUB_SHA: sha };
		const all = ['go=true', 'swift=true', 'bundle=true', 'docs=true', 'actions=true', 'vuln=true', 'scripts=true'];

		test.each([
			['a pull request', pr],
			['a push', push],
		])('%s with only allowed links turns on only what its files need', (_name, env) => {
			const { outputs } = detectWithGit(env, gitFor({ links: ALLOWED_SYMLINKS }));
			expect(outputs.slice(0, 7)).toEqual(['go=false', 'swift=false', 'bundle=false', 'docs=true', 'actions=false', 'vuln=false', 'scripts=false']);
		});

		test.each([
			['a pull request', pr],
			['a push', push],
		])('%s with a link that is not allowed runs every job', (_name, env) => {
			const { log, outputs } = detectWithGit(env, gitFor({ links: { ...ALLOWED_SYMLINKS, x: 'docs/x' } }));
			expect(outputs.slice(0, 7)).toEqual(all);
			expect(log[0]).toContain('is not allowed: every job');
		});

		test.each([
			['a pull request', pr],
			['a push', push],
		])('%s that changes a link runs every job', (_name, env) => {
			const { outputs } = detectWithGit(env, gitFor({ links: ALLOWED_SYMLINKS, raw: [`:120000 000000 ${zero(1)} ${zero(0)} D`, 'CLAUDE.md'] }));
			expect(outputs.slice(0, 7)).toEqual(all);
		});

		test('a pull request whose links can not be listed runs every job and does not fail', () => {
			const { log, outputs } = detectWithGit(pr, gitFor({ fail: true }));
			expect(outputs.slice(0, 7)).toEqual(all);
			expect(log[0]).toContain('cannot check the symbolic links');
		});
	});
});

describe('verdict', () => {
	/**
	 * A `needs` context where detection ran and every job passed.
	 * @param {Record<string, string>} outputs
	 */
	const passing = (outputs = { go: 'true', swift: 'true', bundle: 'true', docs: 'true', actions: 'true', vuln: 'true', scripts: 'true', full: 'true' }) =>
		/** @type {Record<string, {result: string, outputs?: Record<string, string>}>} */ (
			Object.fromEntries(GATED.map((job) => [job, job === 'changes' ? { result: 'success', outputs } : { result: 'success' }]))
		);

	test('every job passed', () => {
		expect(verdict(passing())).toEqual([]);
	});

	test('a job skipped because detection said so passes', () => {
		const needs = passing({ go: 'false', swift: 'false', bundle: 'false', docs: 'true' });
		needs.go.result = 'skipped';
		needs.fuzz.result = 'skipped';
		needs.swift.result = 'skipped';
		expect(verdict(needs)).toEqual([]);
	});

	test('the fuzz shards skipped while detection said to run Go fail', () => {
		const needs = passing({ go: 'true', swift: 'false', bundle: 'true', docs: 'false', full: 'true' });
		needs.fuzz.result = 'skipped';
		expect(verdict(needs)).toEqual(['fuzz: skipped']);
	});

	test('the fuzz shards skipped on a pull request that is not a train into main pass', () => {
		const needs = passing({ go: 'true', swift: 'false', bundle: 'true', docs: 'false', full: 'false' });
		needs.fuzz.result = 'skipped';
		expect(verdict(needs)).toEqual([]);
	});

	test('the fuzz shards skipped while full is missing fail', () => {
		const needs = passing({ go: 'true', swift: 'false', bundle: 'true', docs: 'false' });
		needs.fuzz.result = 'skipped';
		expect(verdict(needs)).toEqual(['fuzz: skipped']);
	});

	test('a failed fuzz shard fails where full is false too', () => {
		const needs = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'true', full: 'false' });
		needs.fuzz.result = 'failure';
		expect(verdict(needs)).toEqual(['fuzz: failure']);
	});

	test('full false does not let the Go job be skipped', () => {
		const needs = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'true', full: 'false' });
		needs.go.result = 'skipped';
		expect(verdict(needs)).toEqual(['go: skipped']);
	});

	test('a failed fuzz shard fails', () => {
		const needs = passing();
		needs.fuzz.result = 'failure';
		expect(verdict(needs)).toEqual(['fuzz: failure']);
	});

	test('the Swift job skipped while detection said to run its bundle steps fails', () => {
		const needs = passing({ go: 'true', swift: 'false', bundle: 'true', docs: 'false' });
		needs.swift.result = 'skipped';
		expect(verdict(needs)).toEqual(['swift: skipped']);
	});

	test('the Swift job skipped while its bundle output is missing fails', () => {
		const needs = passing({ go: 'true', swift: 'false', docs: 'false' });
		needs.swift.result = 'skipped';
		expect(verdict(needs)).toEqual(['swift: skipped']);
	});

	test.each(['failure', 'cancelled'])('a job that ended %s fails', (result) => {
		const needs = passing();
		needs.swift.result = result;
		expect(verdict(needs)).toEqual([`swift: ${result}`]);
	});

	test('a job skipped while detection said to run it fails', () => {
		const needs = passing({ go: 'true', swift: 'false', bundle: 'false', docs: 'true' });
		needs.go.result = 'skipped';
		expect(verdict(needs)).toEqual(['go: skipped']);
	});

	test('docs is never skipped: its prose checks run on every pull request', () => {
		const needs = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'false' });
		needs.docs.result = 'skipped';
		expect(verdict(needs)).toEqual(['docs: skipped']);
	});

	test('the actions job skipped while detection said to run it fails', () => {
		const needs = passing();
		needs.actions.result = 'skipped';
		expect(verdict(needs)).toEqual(['actions: skipped']);
	});

	test('the actions job skipped while its output is missing fails', () => {
		const needs = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'true', full: 'true' });
		needs.actions.result = 'skipped';
		expect(verdict(needs)).toEqual(['actions: skipped']);
	});

	test('the scripts job skipped because detection said so passes, and fails otherwise', () => {
		const skipped = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'true', actions: 'true', vuln: 'true', scripts: 'false', full: 'true' });
		skipped.scripts.result = 'skipped';
		expect(verdict(skipped)).toEqual([]);
		const wrongly = passing();
		wrongly.scripts.result = 'skipped';
		expect(verdict(wrongly)).toEqual(['scripts: skipped']);
		const missing = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'true', actions: 'true', vuln: 'true', full: 'true' });
		missing.scripts.result = 'skipped';
		expect(verdict(missing)).toEqual(['scripts: skipped']);
	});

	test('the actions job skipped because detection said so passes', () => {
		const needs = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'true', actions: 'false', full: 'true' });
		needs.actions.result = 'skipped';
		expect(verdict(needs)).toEqual([]);
	});

	test('a failed actions job fails where detection skipped it elsewhere', () => {
		const needs = passing({ go: 'true', swift: 'true', bundle: 'true', docs: 'true', actions: 'false', full: 'true' });
		needs.actions.result = 'failure';
		expect(verdict(needs)).toEqual(['actions: failure']);
	});

	test('the actions job skipped after a failed detection fails', () => {
		const needs = passing({ actions: 'false' });
		needs.changes.result = 'failure';
		needs.actions.result = 'skipped';
		expect(verdict(needs).at(-1)).toBe('actions: skipped');
	});

	test('a failed detection fails the run, and accepts no skipped job', () => {
		const needs = passing({ go: 'false', swift: 'false', bundle: 'false', docs: 'false' });
		needs.changes.result = 'failure';
		needs.go.result = 'skipped';
		const found = verdict(needs);
		expect(found).toHaveLength(2);
		expect(found[0]).toStartWith('changes: failure');
		expect(found[1]).toBe('go: skipped');
	});

	test('a job missing from needs fails', () => {
		const needs = passing();
		delete needs.swift;
		expect(verdict(needs)).toEqual(['swift: not in needs, so not checked']);
	});

	test('an empty needs context fails', () => {
		expect(verdict({})).toHaveLength(GATED.length);
	});
});

describe('detect', () => {
	const prFiles = () => ['packages/wraithbox-go/a.go'];

	test('a pull request turns on the jobs its files need', () => {
		const { log, outputs } = detect({ GITHUB_EVENT_NAME: 'pull_request', GITHUB_HEAD_REF: 'feat/1-x', GITHUB_BASE_REF: 'main' }, prFiles);
		expect(outputs).toEqual(['go=true', 'swift=false', 'bundle=true', 'docs=false', 'actions=false', 'vuln=true', 'scripts=false', 'full=false']);
		expect(log).toEqual([
			'packages/wraithbox-go/a.go: go bundle vuln (packages/wraithbox-go/**)',
			'full=false: head "feat/1-x" into base "main" is not a train\'s pull request into main (fuzz smoke and Windows Go leg, #753)',
		]);
	});

	test('a pull request that changes only a daemon package turns on the bundle steps', () => {
		const { outputs } = detect({ GITHUB_EVENT_NAME: 'pull_request' }, () => ['packages/wraithbox-go/internal/hostd/session.go']);
		expect(outputs).toEqual(['go=true', 'swift=false', 'bundle=true', 'docs=false', 'actions=false', 'vuln=true', 'scripts=false', 'full=false']);
	});

	test("a train's pull request into main turns on full, and lists its files", () => {
		const { outputs } = detect({ GITHUB_EVENT_NAME: 'pull_request', GITHUB_HEAD_REF: 'train/720', GITHUB_BASE_REF: 'main' }, () => ['docs/a.md']);
		expect(outputs).toEqual(['go=false', 'swift=false', 'bundle=false', 'docs=true', 'actions=false', 'vuln=false', 'scripts=false', 'full=true']);
	});

	test.each(['workflow_dispatch', 'schedule', undefined])('event %p runs every job without listing files', (event) => {
		const { log, outputs } = detect({ GITHUB_EVENT_NAME: event }, () => {
			throw new Error('listed files for an event other than pull_request or push');
		});
		expect(outputs).toEqual(['go=true', 'swift=true', 'bundle=true', 'docs=true', 'actions=true', 'vuln=true', 'scripts=true', 'full=true']);
		expect(log[0]).toEndWith('is neither pull_request nor push: every job');
		expect(log[1]).toStartWith('full=true: event ');
	});

	test('a docs-only push turns on only the docs site, and keeps full', () => {
		const { log, outputs } = detect({ GITHUB_EVENT_NAME: 'push' }, () => ['docs/a.md']);
		expect(outputs).toEqual(['go=false', 'swift=false', 'bundle=false', 'docs=true', 'actions=false', 'vuln=false', 'scripts=false', 'full=true']);
		expect(log[0]).toBe('docs/a.md: docs (docs/**, **/*.md)');
	});

	test('a push that changes a workflow runs every job', () => {
		const { outputs } = detect({ GITHUB_EVENT_NAME: 'push' }, () => ['docs/a.md', '.github/workflows/ci.yml']);
		expect(outputs).toEqual(['go=true', 'swift=true', 'bundle=true', 'docs=true', 'actions=true', 'vuln=true', 'scripts=true', 'full=true']);
	});

	test('a push with a file no rule matches runs every job', () => {
		const { outputs } = detect({ GITHUB_EVENT_NAME: 'push' }, () => ['LICENSE']);
		expect(outputs).toEqual(['go=true', 'swift=true', 'bundle=true', 'docs=true', 'actions=true', 'vuln=true', 'scripts=true', 'full=true']);
	});

	test('a push with no changed file runs every job', () => {
		const { outputs } = detect({ GITHUB_EVENT_NAME: 'push' }, () => []);
		expect(outputs).toEqual(['go=true', 'swift=true', 'bundle=true', 'docs=true', 'actions=true', 'vuln=true', 'scripts=true', 'full=true']);
	});

	test('an error listing the files of a push runs every job, and says why', () => {
		const { log, outputs } = detect({ GITHUB_EVENT_NAME: 'push' }, () => {
			throw new Error('before is not a commit ID');
		});
		expect(outputs).toEqual(['go=true', 'swift=true', 'bundle=true', 'docs=true', 'actions=true', 'vuln=true', 'scripts=true', 'full=true']);
		expect(log[0]).toBe('cannot list the files of the push (before is not a commit ID): every job');
	});

	test('an error listing the files fails the run', () => {
		const failing = () => {
			throw new Error('no merge commit');
		};
		expect(() => detect({ GITHUB_EVENT_NAME: 'pull_request' }, failing)).toThrow('no merge commit');
	});
});

describe('pushFiles', () => {
	const before = 'a'.repeat(40);
	const sha = 'b'.repeat(40);

	/**
	 * A stand-in for git. `known` says whether `before` is in the checkout.
	 * @param {{head?: string, known?: boolean}} state
	 * @param {string[]} calls
	 */
	const stubGit =
		({ head = sha, known = true } = {}, calls = []) =>
		(/** @type {string[]} */ ...args) => {
			calls.push(args.join(' '));
			if (args[0] === 'rev-parse') return `${head}\n`;
			if (args[0] === 'cat-file') {
				if (!known) throw new Error('fatal: Not a valid object name');
				return '';
			}
			return 'docs/a.md\0packages/wraithbox-go/old.go\0';
		};

	test('diffs the commit before the push against HEAD, without rename detection', () => {
		/** @type {string[]} */
		const calls = [];
		expect(pushFiles(stubGit({}, calls), { PUSH_BEFORE: before, GITHUB_SHA: sha })).toEqual(['docs/a.md', 'packages/wraithbox-go/old.go']);
		expect(calls.at(-1)).toBe(`diff --name-only --no-renames -z ${before} HEAD`);
	});

	test.each([
		['a missing before', undefined],
		['an empty before', ''],
		['the all-zero before of a new branch', '0'.repeat(40)],
		['a short ID', 'abc123'],
		['a ref name', 'main'],
		['an option', '--output=x'],
	])('%s throws', (_name, value) => {
		expect(() => pushFiles(stubGit(), { PUSH_BEFORE: value, GITHUB_SHA: sha })).toThrow('is not a commit ID');
	});

	test('a before that is not in the checkout throws', () => {
		expect(() => pushFiles(stubGit({ known: false }), { PUSH_BEFORE: before, GITHUB_SHA: sha })).toThrow('is not in the checkout');
	});

	test('a checkout that is not the pushed commit throws', () => {
		expect(() => pushFiles(stubGit({ head: 'c'.repeat(40) }), { PUSH_BEFORE: before, GITHUB_SHA: sha })).toThrow('is not GITHUB_SHA');
		expect(() => pushFiles(stubGit(), { PUSH_BEFORE: before })).toThrow('is not GITHUB_SHA');
	});

	test('a failing diff throws', () => {
		const git = (/** @type {string[]} */ ...args) => {
			if (args[0] === 'diff') throw new Error('bad object');
			return stubGit()(...args);
		};
		expect(() => pushFiles(git, { PUSH_BEFORE: before, GITHUB_SHA: sha })).toThrow('bad object');
	});
});

describe('full', () => {
	test.each([
		['a push to main', { GITHUB_EVENT_NAME: 'push' }, true],
		['workflow_dispatch', { GITHUB_EVENT_NAME: 'workflow_dispatch' }, true],
		['no event', {}, true],
		["a train's pull request into main", { GITHUB_EVENT_NAME: 'pull_request', GITHUB_HEAD_REF: 'train/720', GITHUB_BASE_REF: 'main' }, true],
		['a pull request into main', { GITHUB_EVENT_NAME: 'pull_request', GITHUB_HEAD_REF: 'ci/753-main-only-legs', GITHUB_BASE_REF: 'main' }, false],
		["a builder's pull request into a train", { GITHUB_EVENT_NAME: 'pull_request', GITHUB_HEAD_REF: 'feat/1-x', GITHUB_BASE_REF: 'train/720' }, false],
		['a train into another train', { GITHUB_EVENT_NAME: 'pull_request', GITHUB_HEAD_REF: 'train/721', GITHUB_BASE_REF: 'train/720' }, false],
		['a branch that only contains train/', { GITHUB_EVENT_NAME: 'pull_request', GITHUB_HEAD_REF: 'fix/train/1', GITHUB_BASE_REF: 'main' }, false],
		['a pull request without refs', { GITHUB_EVENT_NAME: 'pull_request' }, false],
	])('%s: %p', (_name, env, want) => {
		expect(full(env).full).toBe(want);
	});
});

describe('changedFiles', () => {
	/**
	 * A stand-in for git that answers rev-list with the given parent line.
	 * @param {string} revList
	 * @param {string[]} calls
	 */
	const stubGit =
		(revList, calls = []) =>
		(/** @type {string[]} */ ...args) => {
			calls.push(args.join(' '));
			if (args[0] === 'rev-list') return `${revList}\n`;
			return 'docs/a.md\0packages/wraithbox-go/old.go\0';
		};

	test('a merge commit diffs against its first parent, without rename detection', () => {
		/** @type {string[]} */
		const calls = [];
		expect(changedFiles(stubGit('m p1 p2', calls))).toEqual(['docs/a.md', 'packages/wraithbox-go/old.go']);
		expect(calls[1]).toBe('diff --name-only --no-renames -z HEAD^1 HEAD');
	});

	test.each([
		['a commit with one parent', 'c p1'],
		['a root commit', 'c'],
		['an octopus merge', 'm p1 p2 p3'],
	])('%s throws', (_name, revList) => {
		expect(() => changedFiles(stubGit(revList))).toThrow('not the 2 of a pull request merge commit');
	});
});

describe('ci.yml', () => {
	const file = path.join(import.meta.dir, '../.github/workflows/ci.yml');
	const workflow = Bun.YAML.parse(fs.readFileSync(file, 'utf8'));

	test('CI result gates every job except vuln and itself', () => {
		expect(Object.keys(workflow.jobs).sort()).toEqual([...GATED, 'vuln', 'result'].sort());
	});

	test('the fuzz shards run under the Go job\'s condition and full, on Linux', () => {
		expect(workflow.jobs.go.if).toBe("${{ !cancelled() && !(needs.changes.result == 'success' && needs.changes.outputs.go == 'false') }}");
		expect(workflow.jobs.fuzz.if).toBe(
			"${{ !cancelled() && !(needs.changes.result == 'success' && (needs.changes.outputs.go == 'false' || needs.changes.outputs.full == 'false')) }}",
		);
		// Any Ubuntu image: Renovate bumps the version in ci.yml, not here.
		expect(workflow.jobs.fuzz['runs-on']).toMatch(/^ubuntu-\d+\.\d+$/);
	});

	test('the Go job drops only its Windows leg, and only when detection succeeded and full is false', () => {
		const { matrix } = workflow.jobs.go.strategy;
		expect(matrix.os).toContain('windows-2025');
		expect(matrix.exclude).toEqual([
			{ os: "${{ (needs.changes.result == 'success' && needs.changes.outputs.full == 'false') && 'windows-2025' || '' }}" },
		]);
		expect(workflow.jobs.changes.outputs.full).toBe('${{ steps.detect.outputs.full }}');
	});

	test('each push to main has its own concurrency group and is never cancelled', () => {
		expect(workflow.concurrency.group).toBe("${{ github.workflow }}-${{ github.ref == 'refs/heads/main' && github.sha || github.ref }}");
		expect(workflow.concurrency['cancel-in-progress']).toBe("${{ github.ref != 'refs/heads/main' }}");
	});

	test('the actions, vuln and scripts jobs run unless detection succeeded and skipped them', () => {
		for (const job of ['actions', 'vuln', 'scripts']) {
			expect(workflow.jobs[job].needs).toBe('changes');
			expect(workflow.jobs[job].if).toBe(
				`\${{ !cancelled() && !(needs.changes.result == 'success' && needs.changes.outputs.${job} == 'false') }}`,
			);
			expect(workflow.jobs.changes.outputs[job]).toBe(`\${{ steps.detect.outputs.${job} }}`);
		}
	});

	test('a push checks out the whole history, and detect reads the commit before the push', () => {
		const steps = workflow.jobs.changes.steps;
		expect(steps[0].with['fetch-depth']).toBe("${{ github.event_name == 'push' && '0' || '2' }}");
		expect(steps.find((/** @type {{id?: string}} */ s) => s.id === 'detect').env).toEqual({ PUSH_BEFORE: '${{ github.event.before }}' });
	});

	test('CI result needs exactly the gated jobs and always runs', () => {
		expect([...workflow.jobs.result.needs].sort()).toEqual([...GATED].sort());
		expect(workflow.jobs.result.if).toBe('${{ always() }}');
		expect(workflow.jobs.result.name).toBe('CI result');
	});

	/** @type {{name: string, uses?: string, if?: string, with?: Record<string, string>}[]} */
	const swiftSteps = workflow.jobs.swift.steps;
	const step = (/** @type {string} */ name) => swiftSteps.find((s) => s.name === name);

	test('the Swift job runs when either its swift or its bundle output is on', () => {
		expect(workflow.jobs.swift.if).toContain("needs.changes.outputs.swift == 'false' && needs.changes.outputs.bundle == 'false'");
		expect(workflow.jobs.changes.outputs.bundle).toBe('${{ steps.detect.outputs.bundle }}');
	});

	test('a bundle-only run skips the Swift lint, contracts and test steps, and runs the rest', () => {
		const swiftOnly = "${{ !(needs.changes.result == 'success' && needs.changes.outputs.swift == 'false') }}";
		const gated = swiftSteps.filter((s) => s.if === swiftOnly).map((s) => s.name);
		expect(gated).toEqual(['Lint (swift-format + SwiftLint)', 'Contracts (Swift drift)', 'Test']);
		for (const name of ['Build', 'Sign wb-vmd (ad-hoc, hardened runtime)', 'Bundle (ad-hoc Wraith Box.app + entitlement check)']) {
			expect(step(name)?.if).toBeUndefined();
		}
	});

	test('the Swift build cache is saved only by a push to main, to the key and paths it restores', () => {
		const restore = step('Restore Swift build cache');
		const save = step('Save Swift build cache');
		expect(restore?.uses).toStartWith('actions/cache/restore@');
		expect(save?.uses).toStartWith('actions/cache/save@');
		expect(save?.if).toStartWith("${{ github.event_name == 'push' && github.ref == 'refs/heads/main' && ");
		expect(save?.with?.path).toBe(restore?.with?.path);
		expect(save?.with?.key).toBe('${{ steps.swift-cache.outputs.cache-primary-key }}');
		expect(swiftSteps.indexOf(/** @type {any} */ (save))).toBe(swiftSteps.length - 1);
	});

	test('the Swift build cache is trimmed just before the save, and only when it saves', () => {
		const trim = step('Trim Swift build cache');
		const save = step('Save Swift build cache');
		expect(swiftSteps.indexOf(/** @type {any} */ (trim))).toBe(swiftSteps.indexOf(/** @type {any} */ (save)) - 1);
		expect(trim?.if).toBe(save?.if);
	});

	describe('the Go module cache', () => {
		/** @type {{name: string, uses?: string, if?: string, run?: string, with?: Record<string, string>}[]} */
		const goSteps = workflow.jobs.go.steps;
		/** @type {typeof goSteps} */
		const fuzzSteps = workflow.jobs.fuzz.steps;
		const named = (/** @type {typeof goSteps} */ steps, /** @type {string} */ name) => steps.find((s) => s.name === name);

		test('the Go job saves it only on a push to main, to the key and path it restores', () => {
			const restore = named(goSteps, 'Restore Go module cache');
			const save = named(goSteps, 'Save Go module cache');
			expect(restore?.uses).toStartWith('actions/cache/restore@');
			expect(save?.uses).toStartWith('actions/cache/save@');
			expect(save?.if).toStartWith("${{ github.event_name == 'push' && github.ref == 'refs/heads/main' && ");
			expect(save?.with?.path).toBe(restore?.with?.path);
			expect(save?.with?.key).toBe('${{ steps.gomod-cache.outputs.cache-primary-key }}');
			expect(goSteps.indexOf(/** @type {any} */ (save))).toBe(goSteps.length - 1);
		});

		test('the key is the go.sum files and go.work.sum, per OS and architecture', () => {
			const key = named(goSteps, 'Restore Go module cache')?.with?.key ?? '';
			expect(key).toContain("hashFiles('**/go.sum', 'go.work.sum')");
			expect(key).toContain('runner.os');
			expect(key).toContain('runner.arch');
		});

		test('the fuzz job restores the same cache and never saves', () => {
			const goKey = named(goSteps, 'Restore Go module cache')?.with?.key;
			const restore = named(fuzzSteps, 'Restore Go module cache');
			expect(restore?.uses).toStartWith('actions/cache/restore@');
			expect(restore?.with?.key).toBe(goKey);
			expect(fuzzSteps.filter((s) => s.uses?.startsWith('actions/cache/save@') || s.uses?.startsWith('actions/cache@'))).toEqual([]);
		});

		test.each([
			['the Go job', () => goSteps],
			['the fuzz job', () => fuzzSteps],
		])('%s verifies what it restored before it uses Go', (_name, steps) => {
			const list = steps();
			const names = list.map((s) => s.name);
			const restore = names.indexOf('Restore Go module cache');
			expect(names[restore + 1]).toBe('Verify Go module cache');
			expect(list[restore + 1].run).toBe('mise run go:modverify');
			expect(names.indexOf('Lint + format check') === -1 || names.indexOf('Lint + format check') > restore + 1).toBe(true);
		});
	});
});
