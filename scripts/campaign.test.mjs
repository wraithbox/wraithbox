// @ts-check
// Tests for campaign.mjs and campaign-report.mjs. They call the pure
// functions only: nothing runs claude or gh. Run with
// `mise run scripts:test`.
import { describe, expect, test } from 'bun:test';
import { closes, codeSpan, escape, firstApproved, harnessFilesOf, placeOf, renderReport, roundsOf, specsOf } from './campaign-report.mjs';
import {
	addPicks,
	allowanceOf,
	campaignPrs,
	checkLedger,
	claudeArgs,
	clockStart,
	DEFAULT_LIMITS,
	issueList,
	limitReached,
	main,
	newLedger,
	numberFlag,
	onlyOf,
	parseArgs,
	pickedIssues,
	pickRecords,
	picksChanged,
	removePicks,
	resumeRefusal,
	readSession,
	readWaveFile,
	resumeLedger,
	spentOf,
	startRefusal,
	waveEnv,
	waveOk,
	wavePrompt,
} from './campaign.mjs';

const start = new Date('2026-11-08T08:00:00Z');
const hoursLater = (/** @type {number} */ h) => new Date(start.getTime() + h * 3600_000);

/** A wave entry with defaults. @param {Partial<import('./campaign.mjs').Wave>} over */
function wave(over) {
	return {
		k: 1,
		sessionId: 's',
		startedAt: start.toISOString(),
		endedAt: hoursLater(1).toISOString(),
		allowance: { size: 4, usd: 228, until: hoursLater(12).toISOString() },
		costUsd: 0,
		costEstimated: false,
		ended: 'success',
		issues: [],
		prs: [],
		result: '',
		...over,
	};
}

describe('parseArgs', () => {
	test('reads the command, the campaign and the flags', () => {
		expect(parseArgs(['wave', '602', '--size', '5', '--lane', 'mac'])).toEqual({
			command: 'wave',
			campaign: 602,
			args: [],
			flags: { size: '5', lane: 'mac' },
		});
	});
	test('reads arguments before the flags', () => {
		expect(parseArgs(['pick', '954', '815,961'])).toEqual({ command: 'pick', campaign: 954, args: ['815,961'], flags: {} });
	});
	test('refuses a missing or bad campaign number', () => {
		expect(() => parseArgs(['wave'])).toThrow(/usage/);
		expect(() => parseArgs(['wave', 'x'])).toThrow(/usage/);
		expect(() => parseArgs(['wave', '-3'])).toThrow(/usage/);
	});
	test('refuses a flag without a value', () => {
		expect(() => parseArgs(['wave', '602', '--size'])).toThrow(/bad flag/);
		expect(() => parseArgs(['resume', '602', '--hours', '4', '815'])).toThrow(/bad flag/);
	});
	test('pick and unpick take one list, and the others none', () => {
		expect(() => parseArgs(['wave', '602', 'size', '4'])).toThrow(/unexpected argument/);
		expect(() => parseArgs(['pick', '602', '815', '961'])).toThrow(/one list of issues/);
		expect(() => parseArgs(['unpick', '602'])).toThrow(/one list of issues/);
		expect(() => main(['status', '602', 'x'])).toThrow(/unexpected argument/);
	});
	test('refuses an unknown command, an unknown flag and a flag given twice', () => {
		expect(() => parseArgs(['launch', '602'])).toThrow(/unknown command/);
		expect(() => parseArgs(['wave', '602', '--onyl', '970'])).toThrow(/takes no flag "--onyl"/);
		expect(() => parseArgs(['wave', '602', '--only=970,971', '5'])).toThrow(/takes no flag/);
		expect(() => parseArgs(['pick', '602', '815', '--only', '815'])).toThrow(/takes no flag/);
		expect(() => parseArgs(['wave', '602', '--size', '4', '--size', '5'])).toThrow(/given twice/);
	});
});

describe('limits', () => {
	test('defaults are 12 hours, 240 dollars, 50 issues and 50 pull requests', () => {
		expect(newLedger(602, {}, start).limits).toEqual({ ...DEFAULT_LIMITS });
		expect(DEFAULT_LIMITS).toEqual({ hours: 12, usd: 240, issues: 50, prs: 50 });
	});
	test('flags override the defaults and must be positive', () => {
		expect(newLedger(602, { hours: '4', usd: '50' }, start).limits).toEqual({ hours: 4, usd: 50, issues: 50, prs: 50 });
		expect(() => numberFlag({ usd: '0' }, 'usd', 1)).toThrow(/positive/);
		expect(() => numberFlag({ usd: 'lots' }, 'usd', 1)).toThrow(/positive/);
	});
	test('counts issues and pull requests once each, including ones GitHub knows', () => {
		const ledger = newLedger(602, {}, start);
		ledger.waves.push(wave({ issues: [1, 2], prs: [10], costUsd: 20 }), wave({ k: 2, issues: [2, 3], prs: [10, 11], costUsd: 5.5 }));
		expect(spentOf(ledger, hoursLater(2), [11, 12])).toEqual({ hours: 2, usd: 25.5, issues: 3, prs: 3 });
	});
	test('names the first limit reached', () => {
		const limits = { ...DEFAULT_LIMITS };
		const none = { hours: 1, usd: 10, issues: 1, prs: 1 };
		expect(limitReached(limits, none)).toBeNull();
		expect(limitReached(limits, { ...none, hours: 12 })).toMatch(/^hours/);
		expect(limitReached(limits, { ...none, issues: 50 })).toMatch(/^issues/);
		expect(limitReached(limits, { ...none, prs: 50 })).toMatch(/^pull requests/);
	});
	test('dollars are reached when less than a dollar is left above the reserve', () => {
		const limits = { ...DEFAULT_LIMITS };
		const spent = { hours: 1, usd: 0, issues: 0, prs: 0 };
		expect(limitReached(limits, { ...spent, usd: 226.9 })).toBeNull();
		expect(limitReached(limits, { ...spent, usd: 227.1 })).toMatch(/^dollars/);
	});
});

describe('picks', () => {
	test('issueList reads comma-separated issue numbers once each', () => {
		expect(issueList('815, 961,815', 'pick')).toEqual([815, 961]);
	});
	test('issueList refuses anything else', () => {
		for (const bad of [undefined, '', '815,', '#815', '0', '-3', '8.5', '815 961', '1e+23', 'Infinity', '99999999999999999999']) {
			expect(() => issueList(bad, 'pick')).toThrow(/issue numbers/);
		}
	});
	test('pick adds issues with the time, and keeps the first time of a repeat', () => {
		const ledger = newLedger(954, {}, start);
		expect(addPicks(ledger, [815, 961], start).added).toEqual([815, 961]);
		const again = addPicks(ledger, [961, 970], hoursLater(1));
		expect(again.added).toEqual([970]);
		expect(ledger.picked).toEqual([
			{ issue: 815, at: start.toISOString() },
			{ issue: 961, at: start.toISOString() },
			{ issue: 970, at: hoursLater(1).toISOString() },
		]);
		expect(pickedIssues(ledger)).toEqual([815, 961, 970]);
	});
	test('unpick removes picks and names the ones it removed', () => {
		const ledger = newLedger(954, {}, start);
		addPicks(ledger, [815, 961], start);
		expect(removePicks(ledger, [961, 999])).toEqual({ removed: [961], picked: [{ issue: 815, at: start.toISOString() }] });
	});
	test('a ledger from before picks has none, and takes them', () => {
		const old = /** @type {any} */ ({ campaign: 954, startedAt: start.toISOString(), limits: { ...DEFAULT_LIMITS }, train: 'train/954', waves: [] });
		expect(pickedIssues(old)).toEqual([]);
		addPicks(old, [972], start);
		expect(pickedIssues(old)).toEqual([972]);
	});
});

describe('checkLedger', () => {
	const good = () => JSON.parse(JSON.stringify({ ...newLedger(954, {}, start), picked: [{ issue: 815, at: start.toISOString() }] }));
	test('accepts a ledger, one from before picks included', () => {
		expect(checkLedger(good(), 954).picked).toEqual([{ issue: 815, at: start.toISOString() }]);
		const old = good();
		delete old.picked;
		delete old.resumes;
		expect(() => checkLedger(old, 954)).not.toThrow();
	});
	test('refuses a ledger whose values would reach the wave prompt unchecked', () => {
		const cases = [
			(/** @type {any} */ l) => { l.picked = [{ issue: '815 --merge', at: start.toISOString() }]; },
			(/** @type {any} */ l) => { l.picked = [{ issue: 1.5, at: start.toISOString() }]; },
			(/** @type {any} */ l) => { l.picked = [{ issue: 815 }]; },
			(/** @type {any} */ l) => { l.train = 'main'; },
			(/** @type {any} */ l) => { l.train = 'train/954 --merge'; },
			(/** @type {any} */ l) => { l.campaign = 955; },
			(/** @type {any} */ l) => { l.limits.hours = -1; },
			(/** @type {any} */ l) => { l.waves = null; },
			(/** @type {any} */ l) => { l.resumes = [{ at: 'x', limits: l.limits }]; },
			(/** @type {any} */ l) => { l.startedAt = '2026-11-08T08:00:00Z {globalThis.PWNED=1}'; },
			(/** @type {any} */ l) => { l.startedAt = 'Nov 8 2026 <b>x</b>'; },
			(/** @type {any} */ l) => { l.picked = [{ issue: 815, at: '2026-11-08 08:00 {x}' }]; },
			(/** @type {any} */ l) => { l.waves = [{ ...wave({}), k: '1 {globalThis.PWNED=1}' }]; },
			(/** @type {any} */ l) => { l.waves = [{ ...wave({}), endedAt: '2026-11-08T09:00:00.000Z <x>' }]; },
			(/** @type {any} */ l) => { l.waves = [{ ...wave({}), costUsd: '1' }]; },
		];
		for (const spoil of cases) {
			const l = good();
			spoil(l);
			expect(() => checkLedger(l, 954)).toThrow(/ledger of campaign 954 is refused/);
		}
	});
});

describe('waveOk and picksChanged', () => {
	test('a wave entry the script wrote passes, and a field of the wrong type fails', () => {
		expect(waveOk(wave({}))).toBe(true);
		expect(waveOk({ ...wave({}), issues: ['1'] })).toBe(false);
		expect(waveOk({ ...wave({}), allowance: { size: 1, usd: 1, until: 'soon' } })).toBe(false);
		expect(waveOk({ ...wave({}), costEstimated: 'no' })).toBe(false);
	});
	test('a pick record must name its issue in its branch', () => {
		expect(waveOk(wave({ picks: [{ issue: 970, pr: 975, branch: 'fix/970-testdata' }] }))).toBe(true);
		expect(waveOk(wave({ picks: [{ issue: 971, pr: 975, branch: 'fix/970-testdata' }] }))).toBe(false);
		expect(waveOk(wave({ picks: [{ issue: 970, pr: 975, branch: 'fix/970-x --merge' }] }))).toBe(false);
		expect(waveOk({ ...wave({}), picks: 'x' })).toBe(false);
	});
	test('names the picks and the earlier pick records added and removed during a wave', () => {
		const at = start.toISOString();
		const rec = { issue: 2, pr: 9, branch: 'fix/2-x' };
		const before = /** @type {any} */ ({ picked: [{ issue: 1, at }, { issue: 2, at }], waves: [wave({ picks: [] })] });
		const after = /** @type {any} */ ({ picked: [{ issue: 2, at }, { issue: 3, at }], waves: [wave({ picks: [rec] }), wave({ k: 2, picks: [{ issue: 3, pr: 10, branch: 'fix/3-y' }] })] });
		expect(picksChanged(before, after)).toEqual({ added: [3], removed: [1], recordsAdded: ['2:9:fix/2-x'], recordsRemoved: [] });
		const none = /** @type {any} */ ({ waves: [] });
		expect(picksChanged(none, none)).toEqual({ added: [], removed: [], recordsAdded: [], recordsRemoved: [] });
	});
	test('the prompt carries the pick records of issues still picked', () => {
		const ledger = newLedger(954, {}, start);
		addPicks(ledger, [970], start);
		ledger.waves.push(wave({ picks: [{ issue: 970, pr: 975, branch: 'fix/970-testdata' }, { issue: 961, pr: 976, branch: 'fix/961-x' }] }));
		expect(pickRecords(ledger)).toEqual(['970:975:fix/970-testdata']);
		const allowance = { size: 4, usd: 100, until: hoursLater(12).toISOString() };
		expect(wavePrompt(ledger, allowance, {}, 'f').endsWith('--picked 970 --pick-records 970:975:fix/970-testdata')).toBe(true);
	});
	test('start refuses a campaign directory that holds a wave file or record', () => {
		expect(startRefusal(['narrative.json'])).toBeNull();
		expect(startRefusal(['wave-1.json'])).toBe('wave-1.json');
		expect(startRefusal(['record-wave-2.json'])).toBe('record-wave-2.json');
	});
});

describe('wave --only', () => {
	const ledger = newLedger(954, {}, start);
	addPicks(ledger, [815, 961, 970], start);
	test('without --only, the wave picks as before', () => {
		expect(onlyOf(ledger, {}, 5)).toBeNull();
	});
	test('takes picked issues', () => {
		expect(onlyOf(ledger, { only: '970,815' }, 5)).toEqual([970, 815]);
	});
	test('refuses an issue that is not picked, and names it', () => {
		expect(() => onlyOf(ledger, { only: '970,999' }, 5)).toThrow(/aren't picked: #999\b/);
		expect(() => onlyOf(newLedger(954, {}, start), { only: '815' }, 5)).toThrow(/aren't picked: #815/);
	});
	test('refuses more issues than the wave has places', () => {
		expect(() => onlyOf(ledger, { only: '815,961,970' }, 2)).toThrow(/more than the wave's 2 places/);
	});
	test('the prompt carries --only and every pick, which exempts them from the cutoff', () => {
		const allowance = { size: 5, usd: 100, until: hoursLater(12).toISOString() };
		const prompt = wavePrompt(ledger, allowance, { lane: 'mac', 'vm-slots': '2', only: '970,815' }, '/w/wave-3.json');
		expect(prompt).toBe(
			`/wave 5 --campaign 954 --train train/954 --lane mac --vm-slots 2 --until ${allowance.until} --wave-file /w/wave-3.json --only 970,815 --picked 815,961,970`,
		);
		// 970 is numbered above the campaign issue: the dispatcher takes it
		// because it is on --only (the wave skill, "Campaign mode").
		expect(prompt).toContain('--only 970,815');
	});
	test('a prompt with picks but no --only still names the picks for the merge check', () => {
		const allowance = { size: 4, usd: 100, until: hoursLater(12).toISOString() };
		const prompt = wavePrompt(ledger, allowance, {}, 'f');
		expect(prompt).not.toContain('--only');
		expect(prompt.endsWith('--picked 815,961,970')).toBe(true);
	});
	test('a refused --only starts no wave', () => {
		const allowance = { size: 4, usd: 100, until: hoursLater(12).toISOString() };
		expect(() => wavePrompt(ledger, allowance, { only: '962' }, 'f')).toThrow(/aren't picked: #962/);
	});
});

describe('resume', () => {
	test('an ended campaign past its hours resumes with the hours counted again', () => {
		const ledger = newLedger(954, { hours: '10', usd: '300' }, start);
		ledger.waves.push(wave({ issues: [1, 2], prs: [10], costUsd: 112.84 }));
		const resumedAt = hoursLater(14);
		expect(limitReached(ledger.limits, spentOf(ledger, resumedAt))).toMatch(/^hours/);
		resumeLedger(ledger, { hours: '6' }, resumedAt);
		expect(clockStart(ledger)).toBe(resumedAt.toISOString());
		expect(ledger.limits).toEqual({ hours: 6, usd: 300, issues: 50, prs: 50 });
		const spent = spentOf(ledger, hoursLater(15));
		expect(spent).toMatchObject({ hours: 1, usd: 112.84, issues: 2, prs: 1 });
		expect(limitReached(ledger.limits, spent)).toBeNull();
		expect(allowanceOf(ledger, spent, 5).until).toBe(hoursLater(20).toISOString());
	});
	test('a resume keeps the limits it is not given, and each resume is recorded', () => {
		const ledger = newLedger(954, { hours: '10' }, start);
		resumeLedger(ledger, {}, hoursLater(11));
		resumeLedger(ledger, { usd: '400' }, hoursLater(12));
		expect(ledger.resumes?.map((r) => r.limits.usd)).toEqual([240, 400]);
		expect(clockStart(ledger)).toBe(hoursLater(12).toISOString());
		expect(() => resumeLedger(ledger, { hours: '0' }, hoursLater(13))).toThrow(/positive/);
	});
	test('each resume keeps the limits before and after', () => {
		const ledger = newLedger(954, { hours: '10', usd: '300' }, start);
		resumeLedger(ledger, { hours: '6', usd: '400' }, hoursLater(14));
		expect(ledger.resumes).toEqual([
			{
				at: hoursLater(14).toISOString(),
				from: { hours: 10, usd: 300, issues: 50, prs: 50 },
				limits: { hours: 6, usd: 400, issues: 50, prs: 50 },
			},
		]);
	});
	test('refuses while a wave runs, and while the campaign still runs within its limits', () => {
		expect(resumeRefusal({ running: true, stop: 'hours: 10.2 of 10', ended: 'x' })).toMatch(/wave is running/);
		expect(resumeRefusal({ running: false, stop: null, ended: null })).toMatch(/has not ended/);
		expect(resumeRefusal({ running: false, stop: 'hours: 10.2 of 10', ended: null })).toBeNull();
		expect(resumeRefusal({ running: false, stop: null, ended: "the train's CI failed" })).toBeNull();
	});
	test('a ledger never resumed counts from its start', () => {
		expect(clockStart(newLedger(954, {}, start))).toBe(start.toISOString());
	});
});

describe('allowanceOf', () => {
	test('gives what is left, keeping the reserve', () => {
		const ledger = newLedger(602, {}, start);
		const a = allowanceOf(ledger, { hours: 3, usd: 100, issues: 10, prs: 12 }, 6);
		expect(a).toEqual({ size: 6, usd: 128, until: hoursLater(12).toISOString() });
	});
	test('caps the size by the issues and pull requests left', () => {
		const ledger = newLedger(602, {}, start);
		expect(allowanceOf(ledger, { hours: 0, usd: 0, issues: 48, prs: 10 }, 6).size).toBe(2);
		expect(allowanceOf(ledger, { hours: 0, usd: 0, issues: 10, prs: 49 }, 6).size).toBe(1);
		expect(allowanceOf(ledger, { hours: 0, usd: 0, issues: 50, prs: 10 }, 6).size).toBe(0);
	});
});

describe('the headless wave', () => {
	const ledger = newLedger(602, {}, start);
	const allowance = { size: 4, usd: 128.5, until: hoursLater(12).toISOString() };
	test('the prompt carries the campaign, the train and the allowance', () => {
		const prompt = wavePrompt(ledger, allowance, { lane: 'mac', 'vm-slots': '2', milestone: 'V1-M3-network-floor' }, '/w/wave-1.json');
		expect(prompt).toBe(
			`/wave 4 --campaign 602 --train train/602 --lane mac --vm-slots 2 --until ${allowance.until} --wave-file /w/wave-1.json --milestone V1-M3-network-floor`,
		);
	});
	test('refuses a milestone that is not a milestone name', () => {
		for (const bad of ["V1-M4-it's", 'V1-M3-x\n/wave 6 --merge', 'V1-M3-x --only 1', '', 'main']) {
			expect(() => wavePrompt(ledger, allowance, { milestone: bad }, 'f')).toThrow(/milestone name/);
		}
		expect(wavePrompt(ledger, allowance, { milestone: 'post-V1' }, 'f')).toContain('--milestone post-V1');
	});
	test('refuses an unknown lane and more than two VM slots', () => {
		expect(() => wavePrompt(ledger, allowance, { lane: 'host' }, 'f')).toThrow(/lane/);
		expect(() => wavePrompt(ledger, allowance, { 'vm-slots': '3' }, 'f')).toThrow(/at most 2/);
	});
	test('claude gets the dollar share and a session ID', () => {
		const args = claudeArgs('/wave 4', allowance, 'abc');
		expect(args.slice(args.indexOf('--max-budget-usd'), args.indexOf('--max-budget-usd') + 2)).toEqual(['--max-budget-usd', '128.50']);
		expect(args).toContain('--session-id');
		expect(args[0]).toBe('-p');
	});
	test('the wave session waits for its background lead without a ceiling', () => {
		const env = waveEnv({ PATH: '/bin', CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS: '600000' });
		expect(env).toEqual({ PATH: '/bin', CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS: '0' });
	});
});

describe('readSession', () => {
	const allowance = { size: 4, usd: 50, until: '' };
	test('reads the cost and how the session ended', () => {
		const out = JSON.stringify({ total_cost_usd: 12.25, subtype: 'success', result: 'done' });
		expect(readSession(out, false, allowance)).toEqual({ costUsd: 12.25, costEstimated: false, ended: 'success', result: 'done' });
	});
	test('a session that hit its budget still reports its cost', () => {
		const out = JSON.stringify({ total_cost_usd: 50.1, subtype: 'error_max_budget_usd' });
		expect(readSession(out, false, allowance)).toMatchObject({ costUsd: 50.1, ended: 'error_max_budget_usd' });
	});
	test('an ended or garbled session counts at its full share', () => {
		expect(readSession('', true, allowance)).toMatchObject({ costUsd: 50, costEstimated: true, ended: 'timeout' });
		expect(readSession('not json', false, allowance)).toMatchObject({ costUsd: 50, costEstimated: true, ended: 'no output' });
		expect(readSession('{"subtype":"success"}', false, allowance)).toMatchObject({ costUsd: 50, costEstimated: true });
	});
	test('a cost the ledger check would refuse counts as estimated', () => {
		expect(readSession('{"total_cost_usd":-5}', false, allowance)).toMatchObject({ costUsd: 50, costEstimated: true });
		expect(readSession('{"total_cost_usd":1e999}', false, allowance)).toMatchObject({ costUsd: 50, costEstimated: true });
	});
});

describe('readWaveFile and campaignPrs', () => {
	test('keeps only positive whole numbers', () => {
		expect(readWaveFile('{"issues":[1,"2",-3,4.5,5,1e300],"prs":[9]}')).toEqual({ issues: [1, 5], prs: [9], picks: [], missing: false });
	});
	test('keeps a pick record only when its branch names its issue', () => {
		const picks = [
			{ issue: 970, pr: 975, branch: 'fix/970-windows-testdata' },
			{ issue: 971, pr: 976, branch: 'fix/970-windows-testdata' },
			{ issue: 972, pr: '977', branch: 'fix/972-x' },
			{ issue: 973, pr: 978, branch: 'fix/973-x; rm' },
		];
		expect(readWaveFile(JSON.stringify({ picks })).picks).toEqual([{ issue: 970, pr: 975, branch: 'fix/970-windows-testdata' }]);
	});
	test('a missing or broken file counts nothing and says so', () => {
		expect(readWaveFile('')).toEqual({ issues: [], prs: [], picks: [], missing: true });
	});
	const ours = { isCrossRepository: false, author: { login: 'lsimons' } };
	test('matches the Campaign line exactly', () => {
		const prs = [
			{ number: 1, body: 'x\nCampaign: #602\n', ...ours },
			{ number: 2, body: 'Campaign: #6021', ...ours },
			{ number: 3, body: 'see Campaign: #602 elsewhere', ...ours },
			{ number: 4, body: 'Campaign: #602', ...ours },
		];
		expect(campaignPrs(prs, 602)).toEqual([1, 4]);
	});
	test('counts only pull requests from this repository by a trusted author', () => {
		const body = 'Campaign: #602';
		const prs = [
			{ number: 1, body, isCrossRepository: false, author: { login: 'lsimons-bot' } },
			{ number: 2, body, isCrossRepository: true, author: { login: 'lsimons' } },
			{ number: 3, body, isCrossRepository: false, author: { login: 'someone' } },
			{ number: 4, body },
		];
		expect(campaignPrs(prs, 602)).toEqual([1]);
	});
});

describe('report helpers', () => {
	/** @param {Partial<import('./campaign-report.mjs').Pr>} over */
	const pr = (over) => ({ number: 7, title: 't', state: 'MERGED', baseRefName: 'train/602', body: '', files: [], reviews: [], ...over });
	test('escape removes JSX and table breakers', () => {
		expect(escape('a <b> {c} | d\n e')).toBe('a \\<b\\> \\{c\\} \\| d e');
	});
	test('closes reads the closing keywords', () => {
		expect(closes('Closes #12\nfixes #13, Refs #14')).toEqual([12, 13]);
	});
	test('placeOf names where a pull request is', () => {
		expect(placeOf(pr({}))).toBe('on the train');
		expect(placeOf(pr({ state: 'OPEN' }))).toBe('open');
		expect(placeOf(pr({ state: 'OPEN', baseRefName: 'main' }))).toBe('waiting for you (against `main`)');
		expect(placeOf(pr({ state: 'MERGED', baseRefName: 'x`{globalThis.PWNED=1}`' }))).toBe("merged into `x'\\{globalThis.PWNED=1\\}'`");
		expect(placeOf(pr({ state: 'CLOSED' }))).toBe('closed');
	});
	test('rounds and the first verdict come from the code reviews', () => {
		const reviews = [
			{ body: 'Code review, round 1\n...\nVerdict: needs changes' },
			{ body: 'Security review, round 1\nVerdict: approve' },
			{ body: 'Code review, round 2\nVerdict: approve' },
		];
		expect(roundsOf(pr({ reviews }))).toBe(2);
		expect(firstApproved(pr({ reviews }))).toBe(false);
		expect(firstApproved(pr({}))).toBeNull();
	});
	test('harnessFilesOf sees renames, manifests, nested agent files and config, and mise names', () => {
		const files = [
			{ path: 'docs/old-ci.yml', previous: '.github/workflows/ci.yml' },
			{ path: 'packages/new/go.mod' },
			{ path: 'packages/wraithbox-swift/Package.swift' },
			{ path: 'packages/wraithbox-go/CLAUDE.md' },
			{ path: 'packages/x/.claude/settings.json' },
			{ path: '.mcp.json' },
			{ path: 'mise.local.toml' },
			{ path: '.config/mise/config.toml' },
			{ path: 'go.work' },
			{ path: 'mise.lock' },
			{ path: 'packages/wraithbox-go/go.sum' },
			{ path: 'packages/x/.claude' },
			{ path: 'packages/wraithbox-go/.golangci.yaml' },
			{ path: 'packages/x/.swiftlint.yml' },
			{ path: '.swift-format' },
			{ path: 'cspell.json' },
			{ path: 'docs/.vale.ini' },
			{ path: 'mise.ci.toml' },
			{ path: 'mise-tasks/build' },
			{ path: '.tool-versions' },
			{ path: 'packages/wraithbox-doc/package.json' },
			{ path: 'packages/wraithbox-doc/bunfig.toml' },
			{ path: '.npmrc' },
			{ path: 'cspell-words.txt' },
		];
		expect(harnessFilesOf(pr({ files }))).toEqual([
			'.github/workflows/ci.yml',
			'packages/new/go.mod',
			'packages/wraithbox-swift/Package.swift',
			'packages/wraithbox-go/CLAUDE.md',
			'packages/x/.claude/settings.json',
			'.mcp.json',
			'mise.local.toml',
			'.config/mise/config.toml',
			'go.work',
			'mise.lock',
			'packages/x/.claude',
			'packages/wraithbox-go/.golangci.yaml',
			'packages/x/.swiftlint.yml',
			'.swift-format',
			'cspell.json',
			'docs/.vale.ini',
			'mise.ci.toml',
			'mise-tasks/build',
			'.tool-versions',
			'packages/wraithbox-doc/package.json',
			'packages/wraithbox-doc/bunfig.toml',
			'.npmrc',
		]);
	});
	test('harnessFilesOf names harness paths, and not the Vale vocabulary', () => {
		const files = [
			{ path: '.claude/agents/builder.md' },
			{ path: 'AGENTS.md' },
			{ path: '.github/workflows/ci.yml' },
			{ path: '.mise.toml' },
			{ path: 'scripts/campaign.mjs' },
			{ path: 'spikes/vm.entitlements' },
			{ path: '.vale/styles/ai-tells/Dash.yml' },
			{ path: '.vale/styles/config/vocabularies/wraithbox/accept.txt' },
			{ path: 'packages/wraithbox-go/scripts/x.go' },
			{ path: 'docs/agents/campaigns.md' },
		];
		expect(harnessFilesOf(pr({ files }))).toEqual([
			'.claude/agents/builder.md',
			'AGENTS.md',
			'.github/workflows/ci.yml',
			'.mise.toml',
			'scripts/campaign.mjs',
			'spikes/vm.entitlements',
			'.vale/styles/ai-tells/Dash.yml',
		]);
	});
	test('specsOf names spec pages by bare ID and contracts by file', () => {
		const files = [
			{ path: 'docs/spec/S07-egress-gateway/S07-15-allowed-streams.md' },
			{ path: 'docs/spec/S07-egress-gateway/S07-00-egress-gateway.md' },
			{ path: 'docs/spec/S03-requirements.md' },
			{ path: 'packages/wraithbox-go/proto/netd.proto' },
			{ path: 'packages/wraithbox-go/internal/x.go' },
			{ path: 'packages/wraithbox-go/go.mod' },
			{ path: 'packages/wraithbox-go/go.sum' },
			{ path: 'packages/x/.claude' },
			{ path: 'packages/wraithbox-go/.golangci.yaml' },
			{ path: 'packages/x/.swiftlint.yml' },
			{ path: '.swift-format' },
			{ path: 'cspell.json' },
			{ path: 'docs/.vale.ini' },
			{ path: 'mise.ci.toml' },
			{ path: 'mise-tasks/build' },
			{ path: '.tool-versions' },
			{ path: 'packages/wraithbox-doc/package.json' },
			{ path: 'packages/wraithbox-doc/bunfig.toml' },
			{ path: '.npmrc' },
			{ path: 'cspell-words.txt' },
		];
		expect(specsOf(pr({ files }))).toEqual(['S03', 'S07', 'S07-15', '`go.mod`', '`netd.proto`']);
	});
});

describe('renderReport', () => {
	const ledger = newLedger(602, {}, start);
	ledger.waves.push(wave({ issues: [5], prs: [7], costUsd: 30, ended: 'success' }));
	const narrative = {
		slug: 'network-floor',
		title: 'Campaign 2026-11-08: network floor',
		description: 'Seven pull requests on the train.',
		ended: null,
		trainPr: 700,
		summary: 'One wave.',
		choices: ['PR7 keeps the old timeout.'],
		waiting: [],
		attended: [],
		followUps: 2,
		flaky: [801],
	};
	const prs = [
		{ number: 7, title: 'feat(netd): a <tricky> {title}', state: 'MERGED', baseRefName: 'train/602', body: 'Closes #5', files: [{ path: 'a.go' }], reviews: [{ body: 'Code review, round 1\nVerdict: approve' }] },
	];
	const page = renderReport({ ledger, narrative, prs, spent: spentOf(ledger, hoursLater(2)), now: hoursLater(2) });
	test('has frontmatter and a bold status line first', () => {
		expect(page.startsWith('---\ntitle: "Campaign 2026-11-08: network floor"\n')).toBe(true);
		expect(page).toContain('\n**Running.** Campaign I602, train `train/602` in PR700');
	});
	test('lists the pull request with its issue, place and rounds, escaped', () => {
		expect(page).toContain('| PR7 | I5 | feat(netd): a \\<tricky\\> \\{title\\} | on the train | 1 | none | 1 |');
	});
	test('shows the budget and the health figures', () => {
		expect(page).toContain('| Dollars | $30.00 | $240.00 |');
		expect(page).toContain('First code review approved: 1 of 1 pull requests.');
		expect(page).toContain('Flaky tests filed: I801.');
		expect(page).toContain('Nothing.');
	});
	test('before the train pull request exists, names none', () => {
		const first = renderReport({ ledger, narrative: { ...narrative, trainPr: 0 }, prs: [], spent: spentOf(ledger, start), now: start });
		expect(first).not.toContain('PR0');
		expect(first).toContain('in its pull request, not opened yet');
		expect(first).toContain('No pull requests yet.');
	});
	test('an ended campaign says what ended it', () => {
		const ended = renderReport({ ledger, narrative: { ...narrative, ended: 'dollars: 229.00 of 240' }, prs, spent: spentOf(ledger, hoursLater(2)), now: hoursLater(2) });
		expect(ended).toContain('**Ended 2026-11-08: dollars: 229.00 of 240.**');
	});
	test("with the train reporter's body, the content comes first and the figures fold at the bottom", () => {
		const body = '## In short\n\nThe train adds one control.\n';
		const ended = renderReport({ ledger, narrative: { ...narrative, ended: 'the issues were done' }, prs, spent: spentOf(ledger, hoursLater(2)), now: hoursLater(2), body });
		expect(ended).toContain('**Ended 2026-11-08: the issues were done.** Train `train/602` in PR700. To veto a pull request on the train, comment `veto #<pr>` on PR700.\n\n## In short\n');
		expect(ended.indexOf('## In short')).toBeLessThan(ended.indexOf('## The run\n\n<details>'));
		expect(ended).toContain('| Dollars | $30.00 | $240.00 |');
		expect(ended).toContain('| PR7 | I5 |');
		expect(ended).not.toContain('## Choices to veto');
		expect(ended.trimEnd().endsWith('</details>')).toBe(true);
	});
	test('lists no picks and no harness changes when there are none', () => {
		expect(page).toContain('## Picks and harness changes\n\nIssues the maintainer picked for this campaign: none.');
		expect(page).toContain('Pull requests on the train that change a harness path or a dependency manifest:\n\nNone.');
	});
	test('lists the picks and each pull request on the train that changes a harness path', () => {
		const picked = newLedger(602, {}, start);
		addPicks(picked, [969, 971], hoursLater(1));
		const harnessPrs = [
			...prs,
			{ number: 8, title: 'ci: windows leg', state: 'MERGED', baseRefName: 'train/602', body: 'Closes #971', files: [{ path: '.github/workflows/ci.yml' }, { path: 'docs/spec/S02.md' }], reviews: [] },
			{ number: 9, title: 'ci: lint', state: 'OPEN', baseRefName: 'train/602', body: 'Closes #969', files: [{ path: '.mise.toml' }], reviews: [] },
			{ number: 10, title: 'agents', state: 'OPEN', baseRefName: 'main', body: 'Closes #973', files: [{ path: '.claude/skills/x.md' }], reviews: [] },
			{ number: 11, title: 'gone', state: 'CLOSED', baseRefName: 'train/602', body: 'Closes #12', files: [{ path: 'scripts/x.mjs' }], reviews: [] },
		];
		const spent = spentOf(picked, hoursLater(2));
		for (const body of [null, '## In short\n\nx\n']) {
			const out = renderReport({ ledger: picked, narrative, prs: harnessPrs, spent, now: hoursLater(2), body });
			expect(out).toContain('Issues the maintainer picked for this campaign: I969 (2026-11-08 09:00 UTC), I971 (2026-11-08 09:00 UTC).');
			expect(out).toContain('- PR8 (on the train, closes I971): `.github/workflows/ci.yml`\n- PR9 (open, closes I969): `.mise.toml`\n\n');
			expect(out).not.toContain('- PR10 ');
			expect(out).not.toContain('- PR11 ');
		}
	});
	test('after a resume, the hours row says when the clock restarted, and the limits before and after', () => {
		const resumed = newLedger(602, {}, start);
		resumeLedger(resumed, { hours: '4', usd: '300' }, hoursLater(14));
		const out = renderReport({ ledger: resumed, narrative, prs, spent: spentOf(resumed, hoursLater(15)), now: hoursLater(15) });
		expect(out).toContain('| Hours since resumed 2026-11-08 22:00 UTC | 1.0 | 4 |');
		expect(out).toContain(
			'- Resumed 2026-11-08 22:00 UTC: limits 12 hours, $240.00, 50 issues, 50 pull requests before, 4 hours, $300.00, 50 issues, 50 pull requests after.',
		);
	});
	test('a hostile file name from GitHub cannot end a code span and run at build time', () => {
		const hostile = 'scripts/a`{globalThis.PWNED=1}`.mjs';
		const evil = [
			{ number: 12, title: 't', state: 'OPEN', baseRefName: 'train/602', body: 'Closes #5', reviews: [],
				files: [{ path: hostile }, { path: 'x/go.mod`{globalThis.PWNED=2}`/Package.swift' }, { path: 'pkg/`{x}`/go.mod' }] },
		];
		const out = renderReport({ ledger, narrative, prs: evil, spent: spentOf(ledger, hoursLater(2)), now: hoursLater(2) });
		// Outside the frontmatter, every backtick pairs up into a span with
		// no backtick inside, and no brace appears outside a span unescaped.
		const text = out.split('\n---\n').slice(1).join('\n---\n');
		const outside = text.replace(/`[^`\n]*`/g, '');
		expect(outside).not.toContain('`');
		expect(outside).not.toMatch(/(^|[^\\])[{}]/);
		expect(out).toContain(codeSpan(hostile));
		expect(codeSpan(hostile)).toBe("`scripts/a'\\{globalThis.PWNED=1\\}'.mjs`");
	});
	test('a resumed campaign that has not ended again keeps the running layout', () => {
		const out = renderReport({ ledger, narrative: { ...narrative, ended: null }, prs, spent: spentOf(ledger, hoursLater(2)), now: hoursLater(2), body: '## In short\n\nStale body\n' });
		expect(out).toContain('## Choices to veto');
		expect(out).not.toContain('Stale body');
	});
	test('an empty body keeps the running layout', () => {
		const page2 = renderReport({ ledger, narrative, prs, spent: spentOf(ledger, hoursLater(2)), now: hoursLater(2), body: '  ' });
		expect(page2).toContain('## Choices to veto');
	});
});
