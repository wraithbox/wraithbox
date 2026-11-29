// @ts-check
// Run with `bun test scripts/prose-tasks.test.mjs`. Guards the split of
// the spell check into `prose:spell` and `prose:spell-code` (#760).
import { describe, expect, test } from 'bun:test';
import fs from 'node:fs';
import path from 'node:path';

const root = path.join(import.meta.dir, '..');
const mise = Bun.TOML.parse(fs.readFileSync(path.join(root, '.mise.toml'), 'utf8'));
const tasks = /** @type {Record<string, {depends?: string[], run?: string}>} */ (mise.tasks);

/**
 * The tasks a task runs, directly and through `depends`.
 * @param {string} name
 * @param {Set<string>} seen
 * @returns {Set<string>}
 */
function closure(name, seen = new Set()) {
	if (seen.has(name)) return seen;
	seen.add(name);
	for (const dep of tasks[name]?.depends ?? []) closure(dep, seen);
	return seen;
}

/**
 * The glob patterns in a `git ls-files` command of a task, in order.
 * @param {string} name
 * @param {string} prefix `:!` for the exclusions, empty for the inclusions
 * @returns {string[]}
 */
function patterns(name, prefix) {
	const files = /git ls-files[^\n]*/.exec(tasks[name].run ?? '')?.[0] ?? '';
	const found = [...files.matchAll(/'([^']+)'/g)].map((m) => m[1]);
	return prefix ? found.filter((p) => p.startsWith(prefix)).map((p) => p.slice(prefix.length)) : found.filter((p) => !p.startsWith(':'));
}

describe('the spell check of source code', () => {
	test('nothing runs prose:spell-code by default', () => {
		for (const entry of ['ci', 'lint', 'test', 'build', 'typecheck']) {
			expect(closure(entry).has('prose:spell-code')).toBe(false);
		}
		expect(fs.readFileSync(path.join(root, '.github/workflows/ci.yml'), 'utf8')).not.toContain('prose:spell-code');
	});

	test('it only warns: it exits 0 whatever cspell finds', () => {
		expect(tasks['prose:spell-code'].run).toMatch(/\nexit 0\n$/);
	});

	test('prose:spell leaves out the extensions prose:spell-code checks', () => {
		const code = patterns('prose:spell-code', '');
		expect(code.length).toBeGreaterThan(0);
		expect(patterns('prose:spell', ':!').filter((p) => p !== 'CLAUDE.md')).toEqual(code);
	});

	test('prose:spell is part of lint, and fetches cspell first', () => {
		expect(closure('lint').has('prose:spell')).toBe(true);
		expect(tasks['prose:spell'].depends).toEqual(['doc:install-frozen']);
	});
});
