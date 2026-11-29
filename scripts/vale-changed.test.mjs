// @ts-check
// Run with `bun test scripts/vale-changed.test.mjs`.
import { afterEach, beforeEach, describe, expect, test } from 'bun:test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { changedLines, diffArgs, isProse, report } from './vale-changed.mjs';

describe('isProse', () => {
	test.each([
		['docs/spec/S01.md', true],
		['packages/wraithbox-doc/src/content/docs/index.mdx', true],
		['CLAUDE.md', false],
		['CODE_OF_CONDUCT.md', false],
		['packages/wraithbox-go/main.go', false],
		['notes.md.txt', false],
	])('%s is %p', (file, want) => {
		expect(isProse(file)).toBe(want);
	});
});

describe('changedLines', () => {
	const diff = [
		'diff --git a/docs/a.md b/docs/a.md',
		'--- a/docs/a.md',
		'+++ b/docs/a.md',
		'@@ -3 +3,2 @@ heading',
		'-old',
		'+new',
		'+newer',
		'@@ -10,2 +11 @@',
		'@@ -20,0 +20,3 @@',
		'diff --git a/docs/gone.md b/docs/gone.md',
		'--- a/docs/gone.md',
		'+++ /dev/null',
		'@@ -1,4 +0,0 @@',
		'diff --git a/docs/b.md b/docs/b.md',
		'--- a/docs/b.md',
		'+++ b/docs/b.md',
		'@@ -0,0 +1 @@',
	].join('\n');

	test('lists the added and changed ranges, and counts a single line', () => {
		const found = changedLines(diff);
		expect(found.get('docs/a.md')).toEqual([
			[3, 4],
			[11, 11],
			[20, 22],
		]);
		expect(found.get('docs/b.md')).toEqual([[1, 1]]);
	});

	test('a deleted file has no ranges', () => {
		expect(changedLines(diff).has('docs/gone.md')).toBe(false);
	});

	test('an empty diff lists nothing', () => {
		expect(changedLines('').size).toBe(0);
	});
});

describe('report', () => {
	/** @param {number} Line @param {string} Severity */
	const alert = (Line, Severity = 'warning') => ({ Line, Span: [5, 9], Check: 'Google.Passive', Message: 'm', Severity });

	test('prints only the alerts on changed lines', () => {
		const { lines, failed } = report({ 'a.md': [alert(2), alert(3), alert(20)] }, new Map([['a.md', [[3, 4]]]]));
		expect(lines).toEqual(['a.md:3:5: warning Google.Passive: m']);
		expect(failed).toBe(false);
	});

	test('a new file prints every alert', () => {
		const { lines } = report({ 'a.md': [alert(1), alert(99)] }, new Map([['a.md', 'all']]));
		expect(lines).toHaveLength(2);
	});

	test('an error fails the run and prints, on any line', () => {
		const { lines, failed } = report({ 'a.md': [alert(50, 'error')] }, new Map([['a.md', [[3, 4]]]]));
		expect(failed).toBe(true);
		expect(lines).toEqual(['a.md:50:5: error Google.Passive: m']);
	});

	test('a file with no changed range prints no warning', () => {
		const { lines, failed } = report({ 'a.md': [alert(1)] }, new Map());
		expect(lines).toEqual([]);
		expect(failed).toBe(false);
	});
});

describe('changedLines on real git output', () => {
	const scratch = path.join(import.meta.dir, '..', '.scratch');
	/** @type {string} */
	let repo;
	/** @param {string[]} args */
	const git = (...args) => execFileSync('git', ['-C', repo, ...args], { encoding: 'utf8' });

	beforeEach(() => {
		fs.mkdirSync(scratch, { recursive: true });
		repo = fs.mkdtempSync(path.join(scratch, 'vale-changed-'));
		git('init', '-q');
		git('config', 'user.email', 'test@example.com');
		git('config', 'user.name', 'test');
		// Settings a user may have that change the `+++` lines.
		git('config', 'diff.mnemonicPrefix', 'true');
		git('config', 'core.quotePath', 'true');
		git('commit', '-q', '--allow-empty', '-m', 'base');
	});

	afterEach(() => {
		fs.rmSync(repo, { recursive: true, force: true });
	});

	test.each([
		['docs/plain.md'],
		['docs/with space.md'],
		['docs/naïve.md'],
	])('keys %s by its path', (file) => {
		fs.mkdirSync(path.join(repo, 'docs'), { recursive: true });
		fs.writeFileSync(path.join(repo, file), 'one\ntwo\n');
		git('add', '.');
		git('commit', '-q', '-m', 'add');
		const base = git('rev-parse', 'HEAD~1').trim();
		const lines = changedLines(git(...diffArgs(base)));
		expect([...lines.entries()]).toEqual([[file, [[1, 2]]]]);
	});
});
