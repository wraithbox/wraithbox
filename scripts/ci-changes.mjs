// @ts-check
// Decides which jobs of .github/workflows/ci.yml a run needs (#58), and
// checks afterwards that every job either passed or was skipped for that
// reason. `mise run ci` is the full local gate and does not use this.
//
//   bun scripts/ci-changes.mjs detect    # in the `changes` job
//   bun scripts/ci-changes.mjs verdict   # in the `CI result` job
//
// `detect` reads GITHUB_EVENT_NAME. A pull request runs a job only when a
// file it reads changed: the diff is the pull request's merge commit
// against its first parent, the base branch. A push to main does the same
// with the diff of the last commit whose ci.yml run on main passed
// against the pushed commit (#827). So a change whose own run was
// cancelled, never started or failed is tested again by the next push,
// and a failed run is not hidden by a later push that skips its jobs. It
// runs every job instead when the API lists no such run or can't be
// read, when that commit is not in the checkout or not an ancestor of
// HEAD, when HEAD is not GITHUB_SHA, when a tracked symbolic link is not
// on the allowlist or a changed path is a symbolic link
// (ALLOWED_SYMLINKS), and on any other error. workflow_dispatch and every
// other event run everything. It prints one line per file with the rule
// that matched it, and writes `go`, `swift`, `bundle`, `docs`, `actions`,
// `vuln` and `scripts` (`true` or `false`) to GITHUB_OUTPUT. The Swift job runs when
// `swift` or `bundle` is true. `swift` runs all of it, and `bundle` alone
// runs only the build, sign and bundle steps (#354). `actions` runs the
// workflow lint, the audit and the Renovate config check, `vuln` the
// dependency scan (#827), and `scripts` the tests of scripts/ (#320).
//
// It also writes `full`, which runs the fuzz smoke (#753), and `windows`,
// which runs the Windows leg of the Go job (#753, #971). `full` is `true`
// for every event but a pull request, and for a train's pull request into
// main (head `train/**`, base `main`), so the smoke runs about once an
// hour during a campaign and catches a break before it reaches main.
// `windows` is `true` in those cases too, and for a pull request into a
// train (base `train/**`): `go:cross` builds for Windows but runs no
// test there, so a test that fails on Windows alone would first fail on
// the train after its merge, and that ends the campaign. Every other pull
// request gets `false` for both: the local `mise run ci` gate runs the
// fuzz smoke and `go:cross` before each push.
//
// It fails closed. A changed file that no rule matches runs every job,
// and so does an error: the workflow skips a job only when `detect`
// succeeded and wrote `false` for it.
//
// `verdict` reads the `needs` context of the `CI result` job as JSON in
// NEEDS. docs/github-settings.md makes it the one required check,
// because a skipped matrix job never reports
// the per-OS check names. It exits 1 when a job failed or was cancelled,
// when `changes` itself failed, or when a job was skipped that `detect`
// did not skip. A job skipped by `full` counts as skipped by `detect`.
// `windows` only drops a leg of the Go matrix, and a matrix job reports
// one result for all its legs, so `verdict` doesn't read it.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';

/**
 * The outputs of `detect`. `bundle` gates the Swift job's build, sign and
 * bundle steps, and `docs` the site check and build steps. `actions`,
 * `vuln` and `scripts` gate the jobs of those names (#827, #320).
 */
export const OUTPUTS = /** @type {const} */ (['go', 'swift', 'bundle', 'docs', 'actions', 'vuln', 'scripts']);

/** @typedef {typeof OUTPUTS[number]} Output */

const ALL = [...OUTPUTS];

/**
 * Which outputs a changed path turns on. A path matches every rule whose
 * glob fits, and gets the union of their outputs. A path no rule matches
 * turns on all of them. Match liberally: when a path might matter to a
 * job, it runs the job.
 *
 * A rule with `adds` only adds its outputs to a path that another rule
 * matches. A path that only such rules match still turns on every
 * output, so a rule written to run one more job never narrows a path
 * that matched nothing before.
 *
 * `**` matches any number of directories, `*` anything but a `/`.
 * @type {{glob: string, jobs: readonly Output[], adds?: true}[]}
 */
export const RULES = [
	// The toolchain, the CI definition and the scripts it runs.
	{ glob: '.mise.toml', jobs: ALL },
	{ glob: 'mise.lock', jobs: ALL },
	{ glob: '.github/workflows/**', jobs: ALL },
	{ glob: '.github/actions/**', jobs: ALL },
	{ glob: 'renovate.json', jobs: ALL },
	// The scripts job runs `bun test ./scripts`, whose tests read scripts/
	// and ci.yml. Only these rules turn it on, with every unmatched path.
	{ glob: 'scripts/**', jobs: ALL },

	// Every Go file can change what govulncheck finds reachable, so the
	// vulnerability scan reads the Go sources too, not only the lockfiles.
	// The Swift job builds the app bundle (app:bundle), which holds the Go
	// programs, from the layout and check in internal/appbundle and the
	// dev command cmd/wb-dev-app. Any file of the Go module can change a
	// program in the bundle, so every one runs the bundle steps, the only
	// steps of the Swift job that read Go (#354, #362).
	{ glob: 'packages/wraithbox-go/**', jobs: ['go', 'bundle', 'vuln'] },
	{ glob: '.golangci.yml', jobs: ['go'] },
	// The gRPC contracts have a Go and a Swift side.
	{ glob: '**/*.proto', jobs: ['go', 'swift', 'bundle'] },
	{ glob: '**/buf*.yaml', jobs: ['go', 'swift', 'bundle'] },

	// The release number goes into every Go and Swift build's version.
	// swift:build runs the Go stamping tool, so the tool, the package it
	// imports and the Go module and workspace files run the Swift job too.
	{ glob: 'VERSION', jobs: ['go', 'swift', 'bundle'] },
	{ glob: 'packages/wraithbox-go/internal/tools/buildversion/**', jobs: ['go', 'swift', 'bundle'] },
	{ glob: 'packages/wraithbox-go/internal/version/**', jobs: ['go', 'swift', 'bundle'] },
	{ glob: 'packages/wraithbox-go/go.mod', jobs: ['go', 'swift', 'bundle', 'vuln'] },
	{ glob: 'packages/wraithbox-go/go.sum', jobs: ['go', 'swift', 'bundle', 'vuln'] },
	{ glob: 'go.work', jobs: ['go', 'swift', 'bundle', 'vuln'] },
	{ glob: 'go.work.sum', jobs: ['go', 'swift', 'bundle', 'vuln'] },

	// Every Swift input runs the whole Swift job, bundle steps included.
	{ glob: 'packages/wraithbox-swift/**', jobs: ['swift', 'bundle'] },
	// The vulnerability scan reads every lockfile and its ignore list
	// (`mise run vuln:osv`). The Go lockfiles and go.mod have rules above,
	// and mise.lock runs everything.
	{ glob: '**/Package.resolved', jobs: ['swift', 'bundle', 'vuln'], adds: true },
	{ glob: '**/bun.lock', jobs: ['docs', 'vuln'], adds: true },
	// `vuln:osv` scans every tracked file that matches `*bun.lock`,
	// `*go.mod` and `*Package.resolved`, wherever it is. A test ties these
	// globs to the task's patterns. These rules and the two above only add
	// their jobs: a lockfile in a new place still runs every job.
	{ glob: '**/*bun.lock', jobs: ['vuln'], adds: true },
	{ glob: '**/*go.mod', jobs: ['vuln'], adds: true },
	{ glob: '**/*Package.resolved', jobs: ['vuln'], adds: true },
	{ glob: 'osv-scanner.toml', jobs: ['vuln'] },
	{ glob: '.swiftlint.yml', jobs: ['swift', 'bundle'] },
	{ glob: '.swift-format', jobs: ['swift', 'bundle'] },

	// The docs site renders docs/ and its own package. The prose checks
	// run on every pull request and need no rule.
	{ glob: 'docs/**', jobs: ['docs'] },
	{ glob: 'packages/wraithbox-doc/**', jobs: ['docs'] },
	{ glob: '**/*.md', jobs: ['docs'] },
	{ glob: '**/*.mdx', jobs: ['docs'] },
	{ glob: '.vale.ini', jobs: ['docs'] },
	{ glob: '.vale/**', jobs: ['docs'] },
	{ glob: 'cspell*', jobs: ['docs'] },

	// Read by no job that is ever skipped: the agent harness, and the
	// issue forms and labels that `mise run gh:labels` applies.
	{ glob: '.claude/**', jobs: [] },
	{ glob: '.github/ISSUE_TEMPLATE/**', jobs: [] },
	{ glob: '.github/labels*.yml', jobs: [] },
	{ glob: '.github/sync-labels.ts', jobs: [] },
];

/**
 * A regular expression for a glob, anchored at both ends.
 * @param {string} glob
 */
export function globToRegExp(glob) {
	let source = '';
	for (let i = 0; i < glob.length; i++) {
		const char = glob[i];
		if (glob.startsWith('**/', i)) {
			source += '(?:.*/)?';
			i += 2;
		} else if (glob.startsWith('**', i)) {
			source += '.*';
			i += 1;
		} else if (char === '*') {
			source += '[^/]*';
		} else {
			source += char.replace(/[.+?^${}()|[\]\\]/g, '\\$&');
		}
	}
	return new RegExp(`^${source}$`);
}

const MATCHERS = RULES.map((rule) => ({ ...rule, re: globToRegExp(rule.glob) }));

/**
 * The outputs one path turns on, and the rules that decided it.
 * @param {string} file a path relative to the repository root
 * @returns {{jobs: Set<Output>, rules: string[]}}
 */
export function classify(file) {
	const hits = MATCHERS.filter((rule) => rule.re.test(file));
	if (hits.length === 0) return { jobs: new Set(ALL), rules: ['no rule matches: every job'] };
	if (hits.every((rule) => rule.adds)) {
		return { jobs: new Set(ALL), rules: [...hits.map((rule) => rule.glob), 'only rules that add a job match: every job'] };
	}
	return { jobs: new Set(hits.flatMap((rule) => rule.jobs)), rules: hits.map((rule) => rule.glob) };
}

/**
 * The tracked symbolic links that are allowed, each with the target its
 * blob must hold. A tool follows a link, so a change to a link's target
 * is a change to the link's path as well, and chains, linked directories
 * and targets outside the repository make that hard to follow. So every
 * other tracked symbolic link runs every job, until it is listed here
 * with a test that the rules for its own path give no job beyond its
 * target's (#827).
 */
export const ALLOWED_SYMLINKS = /** @type {Record<string, string>} */ ({ 'CLAUDE.md': 'AGENTS.md' });

/** An error that turns on every job, for a pull request or a push. */
export class RunAll extends Error {}

/**
 * Throws `RunAll` when a tracked symbolic link at HEAD isn't allowed or
 * has another target, when a path that changed since `base` is or was a
 * symbolic link (added, deleted or retargeted), and when the links can't
 * be listed.
 * @param {Git} git
 * @param {string} base the commit the changed paths are diffed against
 */
export function checkSymlinks(git, base) {
	try {
		// `<mode> <type> <object ID>`, a tab, the path. The ID has 40 or 64 hex digits.
		for (const line of git('ls-tree', '-r', '-z', 'HEAD').split('\0').filter(Boolean)) {
			if (!line.startsWith('120000 ')) continue;
			const found = /^120000 blob ([0-9a-f]{40}|[0-9a-f]{64})\t(.+)$/s.exec(line);
			if (!found) throw new RunAll(`cannot read the symbolic link entry ${JSON.stringify(line)}`);
			const target = git('cat-file', 'blob', found[1]);
			if (ALLOWED_SYMLINKS[found[2]] !== target) {
				throw new RunAll(`tracked symbolic link ${found[2]} -> ${JSON.stringify(target)} is not allowed`);
			}
		}
		// `:<old mode> <new mode> <old id> <new id> <status>`, a NUL, the path, a NUL.
		const fields = git('diff', '--raw', '--no-renames', '-z', base, 'HEAD').split('\0');
		for (let i = 0; i + 1 < fields.length; i += 2) {
			const modes = /^:(\d+) (\d+) /.exec(fields[i]);
			if (modes?.[1] === '120000' || modes?.[2] === '120000') throw new RunAll(`symbolic link ${fields[i + 1]} changed`);
		}
	} catch (error) {
		if (error instanceof RunAll) throw error;
		throw new RunAll(`cannot check the symbolic links (${error instanceof Error ? error.message : error})`);
	}
}

/**
 * The outputs a set of changed paths turns on, with one log line per path.
 * An empty list turns on everything: there is nothing to judge by.
 * @param {string[]} files
 * @returns {{jobs: Set<Output>, log: string[]}}
 */
export function decide(files) {
	if (files.length === 0) return { jobs: new Set(ALL), log: ['no changed file listed: every job'] };
	/** @type {Set<Output>} */
	const jobs = new Set();
	const log = files.map((file) => {
		const found = classify(file);
		for (const job of found.jobs) jobs.add(job);
		const names = [...found.jobs].join(' ') || 'none';
		return `${file}: ${names} (${found.rules.join(', ')})`;
	});
	return { jobs, log };
}

/**
 * Jobs the workflow may skip, each with the test of the `detect` outputs
 * that skips it. Each test matches the job's `if:` in ci.yml. An output
 * that is missing is not `false`, so the job counts as skipped wrongly.
 * @type {Record<string, (outputs: Record<string, string>) => boolean>}
 */
const SKIPPED_BY = {
	actions: (outputs) => outputs.actions === 'false',
	scripts: (outputs) => outputs.scripts === 'false',
	go: (outputs) => outputs.go === 'false',
	// A pull request that is not a train's into main skips the fuzz smoke (#753).
	fuzz: (outputs) => outputs.go === 'false' || outputs.full === 'false',
	swift: (outputs) => outputs.swift === 'false' && outputs.bundle === 'false',
};

/** Every job `CI result` must list in `needs:`. */
export const GATED = ['changes', 'go', 'fuzz', 'swift', 'scripts', 'docs', 'actions'];

/**
 * One line per reason the run must not pass, or an empty list.
 * @param {Record<string, {result?: string, outputs?: Record<string, string>}>} needs
 *   the `needs` context of the `CI result` job
 * @returns {string[]}
 */
export function verdict(needs) {
	const found = GATED.filter((job) => !(job in needs)).map((job) => `${job}: not in needs, so not checked`);
	const changes = needs.changes;
	const detected = changes?.result === 'success';
	if (changes && !detected) {
		found.push(`changes: ${changes.result}; the jobs ran as if every file changed, but detection must be fixed (scripts/ci-changes.mjs)`);
	}
	for (const [job, { result } = {}] of Object.entries(needs)) {
		if (job === 'changes' || result === 'success') continue;
		const skippedBy = SKIPPED_BY[job];
		const skippedByRule = result === 'skipped' && detected && skippedBy !== undefined && skippedBy(changes?.outputs ?? {});
		if (!skippedByRule) found.push(`${job}: ${result}`);
	}
	return found;
}

/** @typedef {(...args: string[]) => string} Git runs git with the arguments and returns its stdout */

/** @type {Git} */
const runGit = (...args) => execFileSync('git', args, { encoding: 'utf8' });

/**
 * The paths a pull request changes: its merge commit against the base
 * branch, both sides of a rename. Throws unless HEAD is a merge commit.
 * @param {Git} git
 * @returns {string[]}
 */
export function changedFiles(git) {
	const parents = git('rev-list', '--parents', '-n', '1', 'HEAD').trim().split(' ');
	if (parents.length !== 3) throw new Error(`HEAD has ${parents.length - 1} parents, not the 2 of a pull request merge commit`);
	return git('diff', '--name-only', '--no-renames', '-z', 'HEAD^1', 'HEAD').split('\0').filter(Boolean);
}

const COMMIT_ID = /^[0-9a-f]{40}$/;

/** The workflow whose passed runs on main a push diffs against (#827). */
export const WORKFLOW = 'ci.yml';

/** How long the runs list may take, well inside the `changes` job's 5 minutes. */
const FETCH_TIMEOUT_MS = 30_000;

/** The events of a ci.yml run on main that count as a passed run. */
const PASSING_EVENTS = ['push', 'workflow_dispatch'];

/**
 * One workflow run as the GitHub API lists it, with the fields read here.
 * @typedef {{head_sha?: unknown, head_branch?: unknown, event?: unknown, conclusion?: unknown}} Run
 */

/**
 * The passed runs of ci.yml on main, newest first, from the GitHub API.
 * Reads GH_TOKEN (a token with `actions: read`), GITHUB_REPOSITORY and
 * GITHUB_API_URL. Throws on any failure, and when the API hasn't answered
 * within `timeoutMs`, so that a stall ends in the logged every-job path
 * and not in the `changes` job's own timeout, which fails `CI result`.
 * @param {Record<string, string | undefined>} env
 * @param {(url: string, init: RequestInit) => Promise<Response>} fetchRuns
 * @param {number} timeoutMs
 * @returns {Promise<Run[]>}
 */
export async function fetchPassedRuns(env, fetchRuns = fetch, timeoutMs = FETCH_TIMEOUT_MS) {
	const repo = env.GITHUB_REPOSITORY ?? '';
	if (!/^[\w.-]+\/[\w.-]+$/.test(repo)) throw new Error(`GITHUB_REPOSITORY ${JSON.stringify(repo)} is not owner/name`);
	if (!env.GH_TOKEN) throw new Error('GH_TOKEN is not set');
	const api = env.GITHUB_API_URL ?? 'https://api.github.com';
	const url = `${api}/repos/${repo}/actions/workflows/${WORKFLOW}/runs?branch=main&status=success&per_page=100`;
	const signal = AbortSignal.timeout(timeoutMs);
	let body;
	try {
		const response = await fetchRuns(url, {
			headers: { Accept: 'application/vnd.github+json', Authorization: `Bearer ${env.GH_TOKEN}`, 'X-GitHub-Api-Version': '2022-11-28' },
			signal,
		});
		if (!response.ok) throw new Error(`${url} answered ${response.status}`);
		body = await response.json();
	} catch (error) {
		if (signal.aborted) throw new Error(`${url} did not answer within ${timeoutMs} ms`);
		throw error;
	}
	if (!Array.isArray(body?.workflow_runs)) throw new Error(`${url} listed no workflow_runs`);
	return body.workflow_runs;
}

/**
 * The commit a push to main diffs against: the head commit of the newest
 * passed run of ci.yml on main, from a push or workflow_dispatch (#827).
 * That run tested each job whose inputs changed since the passed run it
 * diffed against, and skipped the others, whose inputs were the same as
 * at that commit. So every job has passed on that commit's inputs, and
 * the diff from it to HEAD is what is still untested. Throws, so that
 * `detect` runs every job, when the runs couldn't be listed, when no such
 * run is listed, when HEAD is not the pushed commit, and when the run's
 * commit is not in the checkout (too shallow) or not an ancestor of HEAD
 * (a force push).
 * @param {Git} git
 * @param {Record<string, string | undefined>} env GITHUB_SHA
 * @param {Run[] | Error} runs what `fetchPassedRuns` returned or threw
 * @returns {string}
 */
export function lastPassed(git, env, runs) {
	if (runs instanceof Error) throw new Error(`cannot list the passed runs of ${WORKFLOW} on main (${runs.message})`);
	const head = git('rev-parse', 'HEAD').trim();
	if (head !== (env.GITHUB_SHA ?? '')) throw new Error(`HEAD ${head} is not GITHUB_SHA ${JSON.stringify(env.GITHUB_SHA ?? '')}`);
	const run = runs.find((r) => r?.conclusion === 'success' && r.head_branch === 'main' && PASSING_EVENTS.includes(String(r.event)));
	if (!run) throw new Error(`no passed run of ${WORKFLOW} on main is listed`);
	const sha = String(run.head_sha);
	if (!COMMIT_ID.test(sha)) throw new Error(`the last passed run's commit ${JSON.stringify(sha)} is not a commit ID`);
	try {
		git('cat-file', '-e', `${sha}^{commit}`);
	} catch {
		throw new Error(`the last passed commit ${sha} is not in the checkout`);
	}
	try {
		git('merge-base', '--is-ancestor', sha, 'HEAD');
	} catch {
		throw new Error(`the last passed commit ${sha} is not an ancestor of HEAD`);
	}
	return sha;
}

/**
 * The paths a push changes since `base`, the last passed commit, both
 * sides of a rename.
 * @param {Git} git
 * @param {string} base
 * @returns {string[]}
 */
export function pushFiles(git, base) {
	return git('diff', '--name-only', '--no-renames', '-z', base, 'HEAD').split('\0').filter(Boolean);
}

/**
 * Whether a run gets the fuzz smoke (#753), and why. Every event but a
 * pull request does, and so does a train's pull request into main. A
 * builder's pull request into a train doesn't. `windows` starts from this
 * and adds the pull requests into a train.
 * @param {Record<string, string | undefined>} env the environment, for
 *   GITHUB_EVENT_NAME, GITHUB_HEAD_REF and GITHUB_BASE_REF
 * @returns {{full: boolean, reason: string}}
 */
export function full(env) {
	const event = env.GITHUB_EVENT_NAME ?? '';
	if (event !== 'pull_request') return { full: true, reason: `event ${JSON.stringify(event)} is not pull_request` };
	const head = env.GITHUB_HEAD_REF ?? '';
	const base = env.GITHUB_BASE_REF ?? '';
	const branches = `head ${JSON.stringify(head)} into base ${JSON.stringify(base)}`;
	if (head.startsWith('train/') && base === 'main') return { full: true, reason: `${branches} is a train's pull request into main` };
	return { full: false, reason: `${branches} is not a train's pull request into main` };
}

/**
 * Whether a run gets the Windows Go leg, and why: every run that gets
 * `full`, and a pull request into a train (#971). The campaign ends when
 * the train's CI fails, so a test that fails on Windows alone is caught
 * on the builder's pull request, before it merges into the train.
 * @param {Record<string, string | undefined>} env the environment, for
 *   GITHUB_EVENT_NAME, GITHUB_HEAD_REF and GITHUB_BASE_REF
 * @returns {{windows: boolean, reason: string}}
 */
export function windows(env) {
	const legs = full(env);
	if (legs.full) return { windows: true, reason: legs.reason };
	const base = env.GITHUB_BASE_REF ?? '';
	if (base.startsWith('train/')) return { windows: true, reason: `base ${JSON.stringify(base)} is a train` };
	return { windows: false, reason: `${legs.reason}, and base ${JSON.stringify(base)} is not a train` };
}

/**
 * The log lines and the `name=value` output lines for one run. A
 * pull_request or push event lists the changed files; every other event
 * turns on every output. An error listing the files of a pull request
 * fails the run. For a push it turns on every output (#827).
 * @param {Record<string, string | undefined>} env the environment, for
 *   GITHUB_EVENT_NAME, GITHUB_HEAD_REF and GITHUB_BASE_REF
 * @param {() => string[]} listFiles the changed paths of the pull request
 *   or push
 * @returns {{log: string[], outputs: string[]}}
 */
export function detect(env, listFiles) {
	const event = env.GITHUB_EVENT_NAME ?? '';
	let jobs = new Set(ALL);
	/** @type {string[]} */
	let log = [`event ${JSON.stringify(event)} is neither pull_request nor push: every job`];
	try {
		if (event === 'pull_request' || event === 'push') ({ jobs, log } = decide(listFiles()));
	} catch (error) {
		// RunAll is for either event. Any other error fails a pull request.
		if (event === 'pull_request' && !(error instanceof RunAll)) throw error;
		const what = error instanceof RunAll ? error.message : `cannot list the files of the push (${error instanceof Error ? error.message : error})`;
		log = [`${what}: every job`];
	}
	const legs = full(env);
	const leg = windows(env);
	log = [...log, `full=${legs.full}: ${legs.reason} (fuzz smoke, #753)`, `windows=${leg.windows}: ${leg.reason} (Windows Go leg, #753, #971)`];
	return { log, outputs: [...OUTPUTS.map((output) => `${output}=${jobs.has(output)}`), `full=${legs.full}`, `windows=${leg.windows}`] };
}

/**
 * `detect` as the workflow runs it: the files come from git, and every
 * job runs when `checkSymlinks` throws. A push diffs from the commit
 * `lastPassed` finds in `runs`.
 * @param {Record<string, string | undefined>} env
 * @param {Git} git
 * @param {Run[] | Error} runs the passed runs of ci.yml on main, read
 *   only for a push
 * @returns {{log: string[], outputs: string[]}}
 */
export function detectWithGit(env, git, runs) {
	const push = env.GITHUB_EVENT_NAME === 'push';
	/** @type {string[]} */
	const pushLog = [];
	const files = () => {
		if (!push) {
			const changed = changedFiles(git);
			checkSymlinks(git, 'HEAD^1');
			return changed;
		}
		const base = lastPassed(git, env, runs);
		pushLog.push(`diffing from ${base}, the last commit whose ${WORKFLOW} run on main passed`);
		const changed = pushFiles(git, base);
		checkSymlinks(git, base);
		return changed;
	};
	const found = detect(env, files);
	return { log: [...pushLog, ...found.log], outputs: found.outputs };
}

async function runDetect() {
	/** @type {Run[] | Error} */
	let runs = [];
	if (process.env.GITHUB_EVENT_NAME === 'push') {
		try {
			runs = await fetchPassedRuns(process.env);
		} catch (error) {
			runs = error instanceof Error ? error : new Error(String(error));
		}
	}
	const { log, outputs } = detectWithGit(process.env, runGit, runs);
	for (const line of [...log, ...outputs]) console.log(line);
	if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, `${outputs.join('\n')}\n`);
}

function check() {
	const found = verdict(JSON.parse(process.env.NEEDS ?? '{}'));
	for (const line of found) console.error(line);
	if (found.length === 0) console.log('every job passed, or was skipped because detection said so');
	process.exit(found.length ? 1 : 0);
}

if (import.meta.main) {
	const mode = process.argv[2];
	if (mode === 'detect') await runDetect();
	else if (mode === 'verdict') check();
	else {
		console.error('usage: bun scripts/ci-changes.mjs detect|verdict');
		process.exit(2);
	}
}
