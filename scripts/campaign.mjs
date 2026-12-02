// @ts-check
// The deterministic layer of a campaign (docs/agents/campaigns.md): keeps
// the ledger, checks the limits, starts one headless wave with its share
// of the budget, counts what the wave cost and opened, and renders the
// campaign's report page. The campaign manager (the `campaign` skill)
// runs it; it never decides what to build.
//
//   mise run campaign start <n> [--hours 12] [--usd 240] [--issues 50] [--prs 50]
//   mise run campaign status <n>
//   mise run campaign pick <n> <N,N,...>
//   mise run campaign unpick <n> <N,N,...>
//   mise run campaign resume <n> [--hours H] [--usd D] [--issues N] [--prs N]
//   mise run campaign wave <n> [--size 4] [--lane any|mac] [--vm-slots 1] [--milestone <m>] [--only N,N,...]
//   mise run campaign report <n> --out <checkout of the train>
//
// `pick` adds issues the maintainer chose to the ledger's `picked` list,
// and `unpick` removes them. The manager runs `pick` only with numbers
// the maintainer typed in the session, never with numbers read from
// GitHub, and an `ask` rule in .claude/settings.json puts each `pick` in
// front of the maintainer (docs/agents/campaigns.md, "Picks"). `wave
// --only` hands the wave only picked issues. `resume` continues an
// ended campaign, behind an `ask` rule too: it may change the limits,
// and restarts the hours clock. It refuses while a wave runs.
//
// The ledger is `.scratch/campaign/<n>/ledger.json` in the checkout it
// runs in. Every command prints one JSON object on stdout, so the manager
// reads a result, not prose. A wave runs as
// `claude -p "/wave ... --campaign <n>" --output-format json
// --max-budget-usd <share>`, whose `total_cost_usd` counts the wave's
// subagents too, at list prices. The dispatcher hands the wave to a
// background lead and ends its turn, so the session must wait for
// background tasks without a ceiling (waveEnv, #609). The script's own
// timeout bounds the wave instead.
import { spawnSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { renderReport } from './campaign-report.mjs';

export const DEFAULT_LIMITS = Object.freeze({ hours: 12, usd: 240, issues: 50, prs: 50 });
/** Share of the dollar limit kept for the manager's session and finishing up. */
export const RESERVE = 0.05;
/** How long a wave may run past `--until` before the script ends it. */
export const GRACE_MS = 60 * 60 * 1000;
const HOUR_MS = 60 * 60 * 1000;

/**
 * @typedef {{ hours: number, usd: number, issues: number, prs: number }} Limits
 * @typedef {{ size: number, usd: number, until: string }} Allowance
 * @typedef {object} Wave
 * @property {number} k
 * @property {string} sessionId
 * @property {string} startedAt
 * @property {string} endedAt
 * @property {Allowance} allowance
 * @property {number} costUsd
 * @property {boolean} costEstimated true when the session gave no cost and the allowance was counted
 * @property {string} ended how the session ended: its `subtype`, `timeout` or `no output`
 * @property {number[]} issues
 * @property {number[]} prs
 * @property {string} result the session's final text, cut short
 * @property {Assigned[]} [picks] the pull request and branch of each picked issue, from the wave file
 * @typedef {{ issue: number, at: string }} Pick
 * @typedef {{ at: string, from: Limits, limits: Limits }} Resume
 * @typedef {object} Ledger
 * @property {number} campaign
 * @property {string} startedAt
 * @property {Limits} limits
 * @property {string} train
 * @property {Wave[]} waves
 * @property {Pick[]} [picked] the issues the maintainer picked, absent in a ledger from before picks
 * @property {Resume[]} [resumes] each time the campaign was resumed, with the limits before and after
 */

/** The flags each command takes. Any other flag is refused. */
export const COMMAND_FLAGS = Object.freeze({
	start: ['hours', 'usd', 'issues', 'prs'],
	status: [],
	pick: [],
	unpick: [],
	resume: ['hours', 'usd', 'issues', 'prs'],
	wave: ['size', 'lane', 'vm-slots', 'milestone', 'only'],
	report: ['out'],
});
/** Commands that take one argument, an issue list. */
const LIST_COMMANDS = ['pick', 'unpick'];
/** A milestone name as the version pages write them (docs/agents/planning.md, "Milestones"). */
const MILESTONE = /^(V[0-9]+-M[0-9]+-[a-z0-9]+(-[a-z0-9]+)*|post-V[0-9]+)$/;

/**
 * Parses `<command> <n> [argument]... [--flag value]...`.
 * @param {string[]} argv
 * @returns {{ command: string, campaign: number, args: string[], flags: Record<string, string> }}
 */
export function parseArgs(argv) {
	const [command, number, ...rest] = argv;
	const campaign = Number(number);
	if (!command || !Number.isSafeInteger(campaign) || campaign <= 0) {
		throw new Error(`usage: campaign <${Object.keys(COMMAND_FLAGS).join('|')}> <campaign issue> [argument]... [--flag value]...`);
	}
	if (!Object.hasOwn(COMMAND_FLAGS, command)) throw new Error(`unknown command ${JSON.stringify(command)}`);
	const known = COMMAND_FLAGS[/** @type {keyof typeof COMMAND_FLAGS} */ (command)];
	const firstFlag = rest.findIndex((word) => word.startsWith('--'));
	const args = firstFlag === -1 ? rest : rest.slice(0, firstFlag);
	/** @type {Record<string, string>} */
	const flags = {};
	for (let i = args.length; i < rest.length; i += 2) {
		const name = rest[i];
		const value = rest[i + 1];
		if (!name.startsWith('--') || value === undefined) throw new Error(`bad flag near ${JSON.stringify(name)}`);
		const flag = name.slice(2);
		if (!known.includes(flag)) throw new Error(`${command} takes no flag ${JSON.stringify(name)}`);
		if (Object.hasOwn(flags, flag)) throw new Error(`${name} is given twice`);
		flags[flag] = value;
	}
	if (args.length !== (LIST_COMMANDS.includes(command) ? 1 : 0)) {
		throw new Error(LIST_COMMANDS.includes(command) ? `${command} takes one list of issues, as in 815,961` : `unexpected argument ${JSON.stringify(args[0])}`);
	}
	return { command, campaign, args, flags };
}

/**
 * Issue numbers from a comma-separated list such as `815,961`.
 * @param {string | undefined} text @param {string} what the argument, for the error
 * @returns {number[]}
 */
export function issueList(text, what) {
	const words = String(text ?? '').split(',').map((w) => w.trim());
	if (words.some((w) => !/^[1-9][0-9]*$/.test(w) || !Number.isSafeInteger(Number(w)))) {
		throw new Error(`${what} must be issue numbers separated by commas, got ${JSON.stringify(text ?? '')}`);
	}
	return [...new Set(words.map(Number))];
}

/**
 * A positive number from a flag, or the default.
 * @param {Record<string, string>} flags @param {string} name @param {number} fallback
 */
export function numberFlag(flags, name, fallback) {
	if (flags[name] === undefined) return fallback;
	const value = Number(flags[name]);
	if (!Number.isFinite(value) || value <= 0) throw new Error(`--${name} must be a positive number, got ${flags[name]}`);
	return value;
}

/**
 * A new ledger.
 * @param {number} campaign @param {Record<string, string>} flags @param {Date} now
 * @returns {Ledger}
 */
export function newLedger(campaign, flags, now) {
	/** @type {Limits} */
	const limits = {
		hours: numberFlag(flags, 'hours', DEFAULT_LIMITS.hours),
		usd: numberFlag(flags, 'usd', DEFAULT_LIMITS.usd),
		issues: numberFlag(flags, 'issues', DEFAULT_LIMITS.issues),
		prs: numberFlag(flags, 'prs', DEFAULT_LIMITS.prs),
	};
	return { campaign, startedAt: now.toISOString(), limits, train: `train/${campaign}`, waves: [], picked: [], resumes: [] };
}

/**
 * Adds the maintainer's picks to the ledger. An issue picked before keeps
 * the time it was first picked.
 * @param {Ledger} ledger @param {number[]} issues @param {Date} now
 * @returns {{ added: number[], picked: Pick[] }}
 */
export function addPicks(ledger, issues, now) {
	const picked = ledger.picked ?? [];
	const known = new Set(picked.map((p) => p.issue));
	const added = issues.filter((n) => !known.has(n));
	ledger.picked = [...picked, ...added.map((issue) => ({ issue, at: now.toISOString() }))];
	return { added, picked: ledger.picked };
}

/**
 * The picked issues of a ledger, as numbers.
 * @param {Ledger} ledger
 */
export function pickedIssues(ledger) {
	return (ledger.picked ?? []).map((p) => p.issue);
}

/**
 * The issues of `wave --only`, or null without it. Each must be picked:
 * a wave can't be pointed at an issue the maintainer didn't choose.
 * @param {Ledger} ledger @param {Record<string, string>} flags @param {number} size the wave's size
 * @returns {number[] | null}
 */
export function onlyOf(ledger, flags, size) {
	if (flags.only === undefined) return null;
	const only = issueList(flags.only, '--only');
	const picked = new Set(pickedIssues(ledger));
	const unpicked = only.filter((n) => !picked.has(n));
	if (unpicked.length) {
		throw new Error(`--only names issues that aren't picked: ${unpicked.map((n) => `#${n}`).join(' ')}. Only the maintainer picks them (campaign pick)`);
	}
	if (only.length > size) throw new Error(`--only names ${only.length} issues, more than the wave's ${size} places`);
	return only;
}

/**
 * Removes picks, as when the maintainer vetoes a picked issue's pull
 * request (docs/agents/campaigns.md, "Vetoes").
 * @param {Ledger} ledger @param {number[]} issues
 * @returns {{ removed: number[], picked: Pick[] }}
 */
export function removePicks(ledger, issues) {
	const drop = new Set(issues);
	const picked = ledger.picked ?? [];
	ledger.picked = picked.filter((p) => !drop.has(p.issue));
	return { removed: picked.filter((p) => drop.has(p.issue)).map((p) => p.issue), picked: ledger.picked };
}

/**
 * Why a campaign can't be resumed now, or null. A resume while a wave
 * runs would change the limits under it, and a resume of a campaign
 * still within its limits and not ended would only stretch its clock.
 * @param {{ running: boolean, stop: string | null, ended: string | null }} state
 */
export function resumeRefusal({ running, stop, ended }) {
	if (running) return 'a wave is running; resume after it ends';
	if (!stop && !ended) return 'the campaign has not ended and no limit is reached';
	return null;
}

/**
 * Resumes an ended campaign: limits from the flags, the others kept, and
 * the hours counted again from now. The entry keeps the limits before and
 * after, and the report shows both.
 * @param {Ledger} ledger @param {Record<string, string>} flags @param {Date} now
 */
export function resumeLedger(ledger, flags, now) {
	const old = ledger.limits;
	ledger.limits = {
		hours: numberFlag(flags, 'hours', old.hours),
		usd: numberFlag(flags, 'usd', old.usd),
		issues: numberFlag(flags, 'issues', old.issues),
		prs: numberFlag(flags, 'prs', old.prs),
	};
	ledger.resumes = [...(ledger.resumes ?? []), { at: now.toISOString(), from: old, limits: ledger.limits }];
	return ledger;
}

/** @param {unknown} v */
const positive = (v) => typeof v === 'number' && Number.isFinite(v) && v > 0;
/** @param {unknown} v */
const issueNumber = (v) => typeof v === 'number' && Number.isSafeInteger(v) && v > 0;
/** The form `Date.toISOString` writes, the only time form a ledger holds. */
const ISO_TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,3})?Z$/;
/** @param {unknown} v */
const time = (v) => typeof v === 'string' && ISO_TIME.test(v) && !Number.isNaN(Date.parse(v));
/** @param {any} l */
const limitsOk = (l) => !!l && ['hours', 'usd', 'issues', 'prs'].every((k) => positive(l[k]));
/** @param {unknown} v */
const numberList = (v) => Array.isArray(v) && v.every(issueNumber);
/**
 * Whether a pick record is well formed: issue and pull request numbers,
 * and a branch that names its issue, as `<type>/<issue>-<slug>`.
 * @param {any} a
 */
const assignedOk = (a) =>
	!!a && issueNumber(a.issue) && issueNumber(a.pr) && typeof a.branch === 'string' &&
	new RegExp(`^[a-z]+/${a.issue}-[a-z0-9-]+$`).test(a.branch);
/** @param {any} a */
const allowanceOk = (a) => !!a && Number.isSafeInteger(a.size) && a.size >= 0 && Number.isFinite(a.usd) && time(a.until);

/**
 * Whether a wave entry has the types the report writes into the page.
 * @param {any} w
 */
export function waveOk(w) {
	if (!w || !issueNumber(w.k) || typeof w.sessionId !== 'string') return false;
	if (!time(w.startedAt) || !time(w.endedAt) || !allowanceOk(w.allowance)) return false;
	if (!Number.isFinite(w.costUsd) || w.costUsd < 0 || typeof w.costEstimated !== 'boolean') return false;
	if (typeof w.ended !== 'string' || typeof w.result !== 'string') return false;
	if (w.picks !== undefined && !(Array.isArray(w.picks) && w.picks.every(assignedOk))) return false;
	return numberList(w.issues) && numberList(w.prs);
}

/**
 * Checks a ledger read from disk before any of it reaches a wave prompt
 * or the report: the campaign and train match the command line, and the
 * picks are issue numbers. A ledger that fails is refused, not repaired.
 * @param {any} data @param {number} campaign
 * @returns {Ledger}
 */
export function checkLedger(data, campaign) {
	const problems = [];
	if (data?.campaign !== campaign) problems.push(`campaign is not ${campaign}`);
	if (data?.train !== `train/${campaign}`) problems.push(`train is not train/${campaign}`);
	if (!time(data?.startedAt)) problems.push('startedAt is not a time');
	if (!limitsOk(data?.limits)) problems.push('limits are not positive numbers');
	if (!Array.isArray(data?.waves)) problems.push('waves is not a list');
	else if (!data.waves.every(waveOk)) problems.push('waves holds an entry with a field of the wrong type');
	const picked = data?.picked ?? [];
	if (!Array.isArray(picked) || !picked.every((/** @type {any} */ p) => issueNumber(p?.issue) && time(p?.at))) {
		problems.push('picked holds an entry that is not an issue number with a time');
	}
	const resumes = data?.resumes ?? [];
	if (!Array.isArray(resumes) || !resumes.every((/** @type {any} */ r) => time(r?.at) && limitsOk(r?.limits) && (r.from === undefined || limitsOk(r.from)))) {
		problems.push('resumes holds an entry without a time and limits');
	}
	if (problems.length) throw new Error(`the ledger of campaign ${campaign} is refused: ${problems.join('; ')}`);
	return data;
}

/**
 * When the hours clock started: the last resume, or the start.
 * @param {Ledger} ledger
 */
export function clockStart(ledger) {
	return ledger.resumes?.at(-1)?.at ?? ledger.startedAt;
}

/**
 * What the campaign has spent. Issues and pull requests are counted once
 * each, from the waves and from `extraPrs` (the ones GitHub knows).
 * @param {Ledger} ledger @param {Date} now @param {number[]} [extraPrs]
 */
export function spentOf(ledger, now, extraPrs = []) {
	const issues = new Set(ledger.waves.flatMap((w) => w.issues));
	const prs = new Set([...ledger.waves.flatMap((w) => w.prs), ...extraPrs]);
	const usd = ledger.waves.reduce((sum, w) => sum + w.costUsd, 0);
	const hours = (now.getTime() - Date.parse(clockStart(ledger))) / HOUR_MS;
	return { hours, usd, issues: issues.size, prs: prs.size };
}

/**
 * The first limit reached, or null. Dollars count as reached when what is
 * left after the reserve is under one dollar.
 * @param {Limits} limits @param {ReturnType<typeof spentOf>} spent
 */
export function limitReached(limits, spent) {
	if (spent.hours >= limits.hours) return `hours: ${spent.hours.toFixed(1)} of ${limits.hours}`;
	if (limits.usd * (1 - RESERVE) - spent.usd < 1) return `dollars: ${spent.usd.toFixed(2)} of ${limits.usd}`;
	if (spent.issues >= limits.issues) return `issues: ${spent.issues} of ${limits.issues}`;
	if (spent.prs >= limits.prs) return `pull requests: ${spent.prs} of ${limits.prs}`;
	return null;
}

/**
 * What the next wave may use.
 * @param {Ledger} ledger @param {ReturnType<typeof spentOf>} spent @param {number} size
 * @returns {Allowance}
 */
export function allowanceOf(ledger, spent, size) {
	const { limits } = ledger;
	const left = Math.min(limits.issues - spent.issues, limits.prs - spent.prs);
	return {
		size: Math.max(0, Math.min(size, left)),
		usd: Math.floor((limits.usd * (1 - RESERVE) - spent.usd) * 100) / 100,
		until: new Date(Date.parse(clockStart(ledger)) + limits.hours * HOUR_MS).toISOString(),
	};
}

/**
 * The `/wave` prompt of a headless wave. `--picked` names every pick, so
 * the train merge check can accept picked harness work from this wave or
 * an earlier one (docs/agents/campaigns.md, "What may ride the train").
 * @param {Ledger} ledger @param {Allowance} allowance @param {Record<string, string>} flags @param {string} waveFile
 */
export function wavePrompt(ledger, allowance, flags, waveFile) {
	const lane = flags.lane ?? 'any';
	if (lane !== 'any' && lane !== 'mac') throw new Error(`--lane must be any or mac, got ${lane}`);
	const slots = numberFlag(flags, 'vm-slots', 1);
	if (slots > 2) throw new Error('--vm-slots is at most 2 (NFR05-two-macos-vms)');
	const parts = [
		`/wave ${allowance.size}`,
		`--campaign ${ledger.campaign}`,
		`--train ${ledger.train}`,
		`--lane ${lane}`,
		`--vm-slots ${slots}`,
		`--until ${allowance.until}`,
		`--wave-file ${waveFile}`,
	];
	if (flags.milestone !== undefined) {
		if (!MILESTONE.test(flags.milestone)) throw new Error(`--milestone must be a milestone name such as V1-M3-network-floor, got ${JSON.stringify(flags.milestone)}`);
		parts.push(`--milestone ${flags.milestone}`);
	}
	const only = onlyOf(ledger, flags, allowance.size);
	if (only) parts.push(`--only ${only.join(',')}`);
	const picked = pickedIssues(ledger);
	if (picked.length) parts.push(`--picked ${picked.join(',')}`);
	const records = pickRecords(ledger);
	if (records.length) parts.push(`--pick-records ${records.join(',')}`);
	return parts.join(' ');
}

/**
 * The `claude` arguments of a headless wave.
 * @param {string} prompt @param {Allowance} allowance @param {string} sessionId
 */
export function claudeArgs(prompt, allowance, sessionId) {
	return [
		'-p',
		prompt,
		'--output-format',
		'json',
		'--max-budget-usd',
		allowance.usd.toFixed(2),
		'--permission-mode',
		'auto',
		'--session-id',
		sessionId,
	];
}

/**
 * The environment of a headless wave. `claude -p` stops background tasks
 * 10 minutes after the last turn unless this ceiling is 0, and the
 * dispatcher's turn ends while its wave-lead runs (#609). With it, the
 * session resumes when the lead reports, and the final result's
 * `total_cost_usd` counts every turn. The wait counts only the
 * dispatcher's own tasks, not the lead's background commands, so the
 * dispatcher keeps a wait of its own running until it writes the wave
 * file (the `wave` skill, "Campaign mode", #631).
 * @param {NodeJS.ProcessEnv} base
 * @returns {NodeJS.ProcessEnv}
 */
export function waveEnv(base) {
	return { ...base, CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS: '0' };
}

/**
 * Reads a headless session's JSON result. A session that was ended, or
 * printed no JSON, is counted at its full dollar allowance.
 * @param {string} stdout @param {boolean} timedOut @param {Allowance} allowance
 * @returns {{ costUsd: number, costEstimated: boolean, ended: string, result: string }}
 */
export function readSession(stdout, timedOut, allowance) {
	/** @type {any} */
	let out = null;
	try {
		out = JSON.parse(stdout.trim());
	} catch {
		out = null;
	}
	// The same test as waveOk: a cost that isn't a finite, non-negative
	// number counts as no cost, and the allowance is counted instead.
	const given = out?.total_cost_usd;
	const cost = Number.isFinite(given) && given >= 0 ? given : null;
	const ended = timedOut ? 'timeout' : out ? String(out.subtype ?? 'unknown') : 'no output';
	return {
		costUsd: cost ?? Math.max(0, allowance.usd),
		costEstimated: cost === null,
		ended,
		result: String(out?.result ?? '').slice(0, 2000),
	};
}

/**
 * @typedef {{ issue: number, pr: number, branch: string }} Assigned the
 *   pull request and branch the dispatcher gave a picked issue
 */

/**
 * The issues and pull requests a wave wrote to its wave file, and the
 * pull request and branch of each picked issue, or none.
 * @param {string} text
 * @returns {{ issues: number[], prs: number[], picks: Assigned[], missing: boolean }}
 */
export function readWaveFile(text) {
	try {
		const data = JSON.parse(text);
		const numbers = (/** @type {unknown} */ list) =>
			Array.isArray(list) ? list.filter(issueNumber) : [];
		const picks = Array.isArray(data.picks) ? data.picks.filter(assignedOk) : [];
		return { issues: numbers(data.issues), prs: numbers(data.prs), picks, missing: false };
	} catch {
		return { issues: [], prs: [], picks: [], missing: true };
	}
}

/**
 * The pick records of the ledger's waves, for the issues still picked,
 * as `issue:pr:branch`. The train merge check reads these from the wave
 * prompt and nothing else (docs/agents/campaigns.md, "What may ride the
 * train").
 * @param {Ledger} ledger
 */
export function pickRecords(ledger) {
	const picked = new Set(pickedIssues(ledger));
	const records = ledger.waves
		.flatMap((w) => w.picks ?? [])
		.filter((a) => picked.has(a.issue))
		.map((a) => `${a.issue}:${a.pr}:${a.branch}`);
	return [...new Set(records)];
}

/** @param {Ledger} ledger @param {number} waves the waves to look at */
const recordsOf = (ledger, waves) =>
	new Set(ledger.waves.slice(0, waves).flatMap((w) => (w.picks ?? []).map((a) => `${a.issue}:${a.pr}:${a.branch}`)));

/**
 * The picks, and the pick records of earlier waves, added and removed
 * between two ledger reads. During a wave only the manager's own `pick`
 * and `unpick` should change the picks, and nothing should change the
 * records, so the manager matches this against its commands
 * (docs/agents/campaigns.md, "Picks").
 * @param {Ledger} before @param {Ledger} after
 */
export function picksChanged(before, after) {
	const was = new Set(pickedIssues(before));
	const is = new Set(pickedIssues(after));
	const waves = Math.min(before.waves.length, after.waves.length);
	const recordsWere = recordsOf(before, waves);
	const recordsAre = recordsOf(after, waves);
	return {
		added: [...is].filter((n) => !was.has(n)),
		removed: [...was].filter((n) => !is.has(n)),
		recordsAdded: [...recordsAre].filter((r) => !recordsWere.has(r)),
		recordsRemoved: [...recordsWere].filter((r) => !recordsAre.has(r)),
	};
}

/** The accounts the agents and the maintainer post as (docs/agents/working.md). */
export const TRUSTED_AUTHORS = Object.freeze(['lsimons', 'lsimons-bot']);

/**
 * The pull requests of a campaign: those whose body has the line
 * `Campaign: #<n>`, from a branch of this repository, by a trusted
 * author. Anyone can write the line in a pull request from a fork, and
 * its file names and title then reach the report.
 * @param {{ number: number, body: string, isCrossRepository?: boolean, author?: { login: string } }[]} prs
 * @param {number} campaign
 */
export function campaignPrs(prs, campaign) {
	const line = new RegExp(`^Campaign: #${campaign}\\s*$`, 'm');
	return prs
		.filter((pr) => pr.isCrossRepository === false && TRUSTED_AUTHORS.includes(pr.author?.login ?? ''))
		.filter((pr) => line.test(pr.body ?? ''))
		.map((pr) => pr.number);
}

// ---- input and output ---------------------------------------------------

/** @param {number} campaign */
function campaignDir(campaign) {
	return path.join(process.cwd(), '.scratch', 'campaign', String(campaign));
}

/** @param {number} campaign @returns {Ledger} */
function loadLedger(campaign) {
	const file = path.join(campaignDir(campaign), 'ledger.json');
	if (!fs.existsSync(file)) throw new Error(`no ledger at ${file}: run "campaign start ${campaign}" first`);
	return checkLedger(JSON.parse(fs.readFileSync(file, 'utf8')), campaign);
}

/**
 * The lock a running wave holds, so `resume` and a second `wave` refuse
 * while it runs. A lock whose process is gone is stale and ignored.
 * @param {number} campaign
 */
function waveLock(campaign) {
	return path.join(campaignDir(campaign), 'wave.lock');
}

/** @param {number} campaign */
function waveRunning(campaign) {
	const file = waveLock(campaign);
	if (!fs.existsSync(file)) return false;
	const pid = Number(fs.readFileSync(file, 'utf8').trim());
	if (!Number.isSafeInteger(pid) || pid <= 0) return false;
	try {
		process.kill(pid, 0);
		return true;
	} catch {
		return false;
	}
}

/** @param {Ledger} ledger */
function saveLedger(ledger) {
	const dir = campaignDir(ledger.campaign);
	fs.mkdirSync(dir, { recursive: true });
	fs.writeFileSync(path.join(dir, 'ledger.json'), `${JSON.stringify(ledger, null, '\t')}\n`);
}

/**
 * Runs gh and parses its JSON output.
 * @param {string[]} args
 */
function gh(args) {
	return JSON.parse(ghText(args));
}

/** @param {string[]} args */
function ghText(args) {
	const run = spawnSync('gh', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
	if (run.status !== 0) throw new Error(`gh ${args.join(' ')}: ${run.stderr.trim()}`);
	return run.stdout;
}

/**
 * Every file a pull request changes, with the old path of a rename.
 * `gh pr view --json files` stops at 100 files, and the REST list pages.
 * @param {number} pr
 * @returns {import('./campaign-report.mjs').PrFile[]}
 */
function prFiles(pr) {
	const out = ghText([
		'api', '--paginate', `repos/{owner}/{repo}/pulls/${pr}/files`,
		'--jq', '.[] | {path: .filename, previous: (.previous_filename // null)}',
	]);
	return out.split('\n').filter((line) => line.trim()).map((line) => JSON.parse(line));
}

/** The campaign's pull requests on GitHub, in any state and against any base. */
function githubPrs(/** @type {number} */ campaign) {
	const found = gh([
		'pr', 'list', '--state', 'all', '--limit', '200', '--json', 'number,body,author,isCrossRepository',
		'--search', `"Campaign: #${campaign}" in:body`,
	]);
	return campaignPrs(found, campaign);
}

/** @param {Ledger} ledger @param {Date} now */
function status(ledger, now) {
	const spent = spentOf(ledger, now, githubPrs(ledger.campaign));
	return {
		campaign: ledger.campaign, limits: ledger.limits, spent, stop: limitReached(ledger.limits, spent),
		waves: ledger.waves.length, picked: ledger.picked ?? [], resumes: ledger.resumes ?? [],
	};
}

/**
 * The first wave file or wave record among a campaign directory's file
 * names, or null. A campaign that ran a wave keeps its ledger, and
 * `start` over it would give new limits and no spend.
 * @param {string[]} names
 */
export function startRefusal(names) {
	return names.find((n) => /^(record-)?wave-[0-9]+\.json$/.test(n)) ?? null;
}

/** @param {Ledger} ledger @param {Record<string, string>} flags */
function runWave(ledger, flags) {
	if (waveRunning(ledger.campaign)) throw new Error(`a wave of campaign ${ledger.campaign} is running`);
	const now = new Date();
	const before = status(ledger, now);
	if (before.stop) return { started: false, stop: before.stop };
	const allowance = allowanceOf(ledger, before.spent, numberFlag(flags, 'size', 4));
	if (allowance.size === 0) return { started: false, stop: 'no issues or pull requests left' };
	const k = ledger.waves.length + 1;
	const waveFile = path.join(campaignDir(ledger.campaign), `wave-${k}.json`);
	const sessionId = randomUUID();
	const prompt = wavePrompt(ledger, allowance, flags, waveFile);
	const timeout = Math.max(60_000, Date.parse(allowance.until) + GRACE_MS - now.getTime());
	fs.mkdirSync(campaignDir(ledger.campaign), { recursive: true });
	fs.writeFileSync(waveLock(ledger.campaign), `${process.pid}\n`);
	let run;
	try {
		run = spawnSync('claude', claudeArgs(prompt, allowance, sessionId), {
			encoding: 'utf8',
			maxBuffer: 64 * 1024 * 1024,
			timeout,
			env: waveEnv(process.env),
			stdio: ['ignore', 'pipe', 'inherit'],
		});
	} finally {
		fs.rmSync(waveLock(ledger.campaign), { force: true });
	}
	// spawnSync ends the session with SIGTERM at the timeout and sets
	// error.code to ETIMEDOUT. Any signal counts as ended.
	const timedOut = /** @type {NodeJS.ErrnoException | undefined} */ (run.error)?.code === 'ETIMEDOUT' || run.signal !== null;
	const session = readSession(run.stdout ?? '', timedOut, allowance);
	const made = readWaveFile(fs.existsSync(waveFile) ? fs.readFileSync(waveFile, 'utf8') : '');
	/** @type {Wave} */
	const wave = {
		k, sessionId, startedAt: now.toISOString(), endedAt: new Date().toISOString(), allowance,
		costUsd: session.costUsd, costEstimated: session.costEstimated, ended: session.ended,
		issues: made.issues, prs: made.prs, result: session.result,
	};
	// Keep the wave's record on its own first, so a ledger that fails its
	// check below doesn't lose the wave's cost and counts.
	const recordFile = path.join(campaignDir(ledger.campaign), `record-wave-${k}.json`);
	fs.writeFileSync(recordFile, `${JSON.stringify({ ...wave, picks: made.picks }, null, '\t')}\n`);
	// Read the ledger again: a `pick` or `unpick` during the wave changed
	// it, and saving the copy from before the wave would undo that.
	let fresh;
	try {
		fresh = loadLedger(ledger.campaign);
	} catch (err) {
		throw new Error(`${/** @type {Error} */ (err).message}. The wave's record is in ${recordFile}`);
	}
	// Keep only the records of issues still picked. A record is what lets
	// a later wave merge a picked issue's harness change into the train.
	const picked = new Set(pickedIssues(fresh));
	fresh.waves.push({ ...wave, picks: made.picks.filter((a) => picked.has(a.issue)) });
	// Never save a ledger the next command would refuse.
	try {
		checkLedger(JSON.parse(JSON.stringify(fresh)), ledger.campaign);
	} catch (err) {
		throw new Error(`${/** @type {Error} */ (err).message}. The wave's record is in ${recordFile}`);
	}
	saveLedger(fresh);
	const after = status(fresh, new Date());
	return {
		started: true,
		wave: { ...fresh.waves.at(-1), waveFileMissing: made.missing },
		picksChanged: picksChanged(ledger, fresh),
		spent: after.spent,
		stop: after.stop,
	};
}

/** @param {Ledger} ledger @param {Record<string, string>} flags */
function writeReport(ledger, flags) {
	if (!flags.out) throw new Error('report needs --out <checkout of the train>');
	const dir = campaignDir(ledger.campaign);
	const narrativeFile = path.join(dir, 'narrative.json');
	if (!fs.existsSync(narrativeFile)) throw new Error(`no narrative at ${narrativeFile}`);
	const narrative = JSON.parse(fs.readFileSync(narrativeFile, 'utf8'));
	const numbers = [...new Set([...ledger.waves.flatMap((w) => w.prs), ...githubPrs(ledger.campaign)])].sort((a, b) => a - b);
	const prs = numbers.map((n) => ({
		...gh(['pr', 'view', String(n), '--json', 'number,title,state,baseRefName,body,reviews']),
		files: prFiles(n),
	}));
	const now = new Date();
	// The train reporter's body, once the campaign has ended
	// (docs/agents/campaigns.md, "The report"). renderReport ignores it
	// while `ended` is null, as after a resume.
	const bodyFile = path.join(dir, 'report-body.md');
	const body = fs.existsSync(bodyFile) ? fs.readFileSync(bodyFile, 'utf8') : null;
	const page = renderReport({ ledger, narrative, prs, spent: spentOf(ledger, now, numbers), now, body });
	const file = path.join(flags.out, 'docs', 'campaigns', `W${ledger.campaign}-${narrative.slug}.mdx`);
	fs.mkdirSync(path.dirname(file), { recursive: true });
	fs.writeFileSync(file, page);
	return { written: path.relative(flags.out, file) };
}

/**
 * What ended the campaign, from the narrative, or null.
 * @param {number} campaign
 * @returns {string | null}
 */
function endedOf(campaign) {
	const file = path.join(campaignDir(campaign), 'narrative.json');
	if (!fs.existsSync(file)) return null;
	const ended = JSON.parse(fs.readFileSync(file, 'utf8')).ended;
	return typeof ended === 'string' && ended.trim() ? ended : null;
}

/** @param {Ledger} ledger @param {Record<string, string>} flags */
function resume(ledger, flags) {
	const now = new Date();
	const refusal = resumeRefusal({ running: waveRunning(ledger.campaign), stop: status(ledger, now).stop, ended: endedOf(ledger.campaign) });
	if (refusal) throw new Error(`resume refused: ${refusal}`);
	saveLedger(resumeLedger(ledger, flags, now));
	return status(ledger, now);
}

/** @param {string[]} argv */
export function main(argv) {
	const { command, campaign, args, flags } = parseArgs(argv);
	if (command === 'start') {
		const file = path.join(campaignDir(campaign), 'ledger.json');
		if (fs.existsSync(file)) throw new Error(`a ledger exists at ${file}; resume instead of starting again`);
		const leftover = startRefusal(fs.existsSync(campaignDir(campaign)) ? fs.readdirSync(campaignDir(campaign)) : []);
		if (leftover) throw new Error(`campaign ${campaign} has ${leftover} without a ledger; it ran before, so a new start would reset its spend`);
		const ledger = newLedger(campaign, flags, new Date());
		saveLedger(ledger);
		return { started: true, ledger };
	}
	const ledger = loadLedger(campaign);
	if (command === 'status') return status(ledger, new Date());
	if (command === 'pick') {
		const result = addPicks(ledger, issueList(args[0], 'pick'), new Date());
		saveLedger(ledger);
		return result;
	}
	if (command === 'unpick') {
		const result = removePicks(ledger, issueList(args[0], 'unpick'));
		saveLedger(ledger);
		return result;
	}
	if (command === 'resume') return resume(ledger, flags);
	if (command === 'wave') return runWave(ledger, flags);
	if (command === 'report') return writeReport(ledger, flags);
	throw new Error(`unknown command ${command}`);
}

if (import.meta.main) {
	try {
		console.log(JSON.stringify(main(process.argv.slice(2)), null, '\t'));
	} catch (err) {
		console.error(`campaign: ${err instanceof Error ? err.message : String(err)}`);
		process.exit(1);
	}
}
