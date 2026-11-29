// @ts-check
// Vale over the lines a branch changed (`mise run prose:lint-changed`, #760).
// A full `prose:lint` prints about 3,200 warnings, nearly all on lines
// nobody is working on, and agents then reword text to quiet them. This
// lints the Markdown and MDX files changed against the merge base with
// origin/main, and prints only the alerts on changed lines. A file new
// to git counts every line as changed. CI and `mise run ci` keep the full
// `prose:lint`.
//
//   bun scripts/vale-changed.mjs [base]    # base defaults to origin/main
//
// Exits 1 when Vale reports an error alert in a changed file, on any
// line, or when a command fails. Warnings never fail it.
import { execFileSync } from 'node:child_process';

/** The files `prose:lint` skips. */
const SKIPPED = new Set(['CLAUDE.md', 'CODE_OF_CONDUCT.md']);

/**
 * Whether Vale lints a path, as `prose:lint` selects them.
 * @param {string} file
 */
export function isProse(file) {
	return /\.mdx?$/.test(file) && !SKIPPED.has(file);
}

/**
 * The changed line ranges per file, from `git diff -U0` output. A deleted
 * file has none. A range is `[first, last]`, both counted.
 * @param {string} diff
 * @returns {Map<string, [number, number][]>}
 */
export function changedLines(diff) {
	/** @type {Map<string, [number, number][]>} */
	const files = new Map();
	/** @type {[number, number][] | undefined} */
	let ranges;
	for (const line of diff.split('\n')) {
		if (line.startsWith('+++ ')) {
			// A name with a space ends in a tab (git's `+++` line format).
			const name = line.slice(4).replace(/\t$/, '');
			ranges = name === '/dev/null' ? undefined : [];
			if (ranges) files.set(name.replace(/^b\//, ''), ranges);
			continue;
		}
		const hunk = /^@@ -\S+ \+(\d+)(?:,(\d+))? @@/.exec(line);
		if (!hunk || !ranges) continue;
		const start = Number(hunk[1]);
		const count = hunk[2] === undefined ? 1 : Number(hunk[2]);
		if (count > 0) ranges.push([start, start + count - 1]);
	}
	return files;
}

/**
 * @typedef {object} Alert one entry of Vale's JSON output
 * @property {number} Line
 * @property {number[]} Span
 * @property {string} Check
 * @property {string} Message
 * @property {string} Severity
 */

/**
 * The lines to print, and whether the run fails.
 * @param {Record<string, Alert[]>} output Vale's `--output=JSON`
 * @param {Map<string, [number, number][] | 'all'>} changed the changed
 *   ranges per file, or `all` for a file that is new
 * @returns {{lines: string[], failed: boolean}}
 */
export function report(output, changed) {
	/** @type {string[]} */
	const lines = [];
	let failed = false;
	for (const [file, alerts] of Object.entries(output)) {
		const ranges = changed.get(file);
		for (const alert of alerts) {
			if (alert.Severity === 'error') failed = true;
			const touched = ranges === 'all' || ranges?.some(([first, last]) => alert.Line >= first && alert.Line <= last);
			if (touched || alert.Severity === 'error') {
				lines.push(`${file}:${alert.Line}:${alert.Span[0]}: ${alert.Severity} ${alert.Check}: ${alert.Message}`);
			}
		}
	}
	return { lines, failed };
}

/**
 * @param {string[]} args
 * @returns {string}
 */
const git = (...args) => execFileSync('git', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });

/**
 * The `git diff` arguments for the changed lines against `mergeBase`.
 * The prefixes are fixed, so `diff.mnemonicPrefix` or `diff.noprefix` in
 * a user's config can't change the `b/` that `changedLines` strips, and
 * `core.quotePath=false` keeps non-ASCII names as they are.
 * @param {string} mergeBase
 */
export function diffArgs(mergeBase) {
	return ['-c', 'core.quotePath=false', 'diff', '-U0', '--no-renames', '--no-color', '--src-prefix=a/', '--dst-prefix=b/', mergeBase];
}

function run() {
	const base = process.argv[2] ?? 'origin/main';
	const mergeBase = git('merge-base', 'HEAD', base).trim();
	/** @type {Map<string, [number, number][] | 'all'>} */
	const changed = new Map(changedLines(git(...diffArgs(mergeBase))));
	for (const file of git('ls-files', '-z', '--others', '--exclude-standard').split('\0').filter(Boolean)) changed.set(file, 'all');
	const files = [...changed.keys()].filter(isProse);
	if (files.length === 0) {
		console.log(`prose:lint-changed: no Markdown or MDX file changed against ${base}`);
		return;
	}
	let json = '{}';
	try {
		json = execFileSync('vale', ['--output=JSON', ...files], { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
	} catch (error) {
		// Vale exits 1 when it reports an error alert, and still prints the JSON.
		const stdout = /** @type {{status?: number, stdout?: string}} */ (error).stdout;
		if (/** @type {{status?: number}} */ (error).status !== 1 || !stdout) throw error;
		json = stdout;
	}
	const { lines, failed } = report(JSON.parse(json), changed);
	for (const line of lines) console.log(line);
	console.log(`prose:lint-changed: ${lines.length} alert(s) on ${files.length} changed file(s) against ${base}`);
	process.exit(failed ? 1 : 0);
}

if (import.meta.main) run();
