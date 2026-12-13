#!/usr/bin/env node
// Read-only, fail-closed portfolio PR inventory. No repository mutations.
import { open } from 'node:fs/promises';
import { constants } from 'node:fs';
const DEFAULT_REPOS = 'dporkka/adacavo,nulang-org/nulang,dporkka/nulang-cloud,dporkka/dev-plane';
const PAGE_SIZE = 100;
const DAY_MS = 24 * 60 * 60 * 1000;

export function validateRepositories(value) {
  const repos = value.split(',').map(s => s.trim());
  const seen = new Set();
  const valid = s => /^(?!-)[A-Za-z0-9-]{1,39}(?<!-)\/(?!\.\.?$)[A-Za-z0-9_.-]{1,100}$/.test(s);
  if (repos.length === 0 || repos.some(s => !valid(s))) {
    throw new Error('Invalid repository list; expected owner/name comma-separated');
  }
  for (const repo of repos) {
    if (seen.has(repo)) throw new Error(`Duplicate repository: ${repo}`);
    seen.add(repo);
  }
  return repos;
}

function validateArray(value, path) {
  if (!Array.isArray(value)) throw new Error(`Unexpected GitHub response at ${path}: array required`);
  return value;
}

async function listPulls(repo, getJson, { since = null, maxPages = 20, state = 'all' } = {}) {
  if (!Number.isSafeInteger(maxPages) || maxPages < 1) throw new Error('Invalid maxPages');
  const items = [];
  for (let page = 1; page <= maxPages; page++) {
    const path = `/repos/${repo}/pulls?state=${state}&sort=created&direction=desc&per_page=${PAGE_SIZE}&page=${page}`;
    const pageItems = validateArray(await getJson(path), path);
    let exhaustedByDate = false;
    for (const pr of pageItems) {
      if (!pr || !Number.isInteger(pr.number) || !pr.created_at || !pr.head?.sha) {
        throw new Error(`Incomplete PR metadata at ${path}`);
      }
      if (since && Date.parse(pr.created_at) < since.getTime()) {
        exhaustedByDate = true;
        break;
      }
      items.push(pr);
    }
    if (exhaustedByDate || pageItems.length < PAGE_SIZE) return items;
  }
  throw new Error(`PR inventory incomplete for ${repo}; maxPages limit reached (increase --max-pages)`);
}

export function listRecentPulls(repo, getJson, { since, maxPages = 20 }) {
  if (!(since instanceof Date) || Number.isNaN(since.getTime())) throw new Error('Valid since date required');
  return listPulls(repo, getJson, { since, maxPages, state: 'all' });
}

export function listOpenPulls(repo, getJson, { maxPages = 20 } = {}) {
  return listPulls(repo, getJson, { maxPages, state: 'open' });
}

export function classifyChecks(checkRuns, statuses) {
  if (!Array.isArray(checkRuns) || !Array.isArray(statuses)) throw new Error('CI evidence must be arrays');
  if (checkRuns.length + statuses.length === 0) return 'no-evidence';
  const failure = new Set(['failure', 'cancelled', 'timed_out', 'action_required', 'startup_failure', 'error']);
  if (checkRuns.some(x => failure.has(x.conclusion)) || statuses.some(x => failure.has(x.state))) return 'failed';
  if (checkRuns.some(x => x.status !== 'completed') || statuses.some(x => x.state === 'pending')) return 'pending';
  if (checkRuns.some(x => x.conclusion !== 'success') || statuses.some(x => x.state !== 'success')) return 'incomplete';
  return 'passing-observed-only'; // Not sufficient for branch protection / review / deployment.
}

const ATTENTION_LIMIT = 5;

function safeEvidenceUrl(value) {
  if (typeof value !== 'string' || value.length > 2048 || /[\s<>\x00-\x1f]/.test(value)) return null;
  try {
    const url = new URL(value);
    if (url.protocol !== 'https:' || !url.hostname || url.username || url.password) return null;
    return url.href;
  } catch {
    return null;
  }
}

function attentionOutcome(item, source) {
  if (source === 'commit-status') return typeof item.state === 'string' ? item.state : 'unknown';
  if (typeof item.conclusion === 'string' && item.conclusion.length) return item.conclusion;
  return item.status === 'completed' ? 'unknown' : (item.status || 'unknown');
}

function attentionPriority(outcome) {
  if (outcome === 'startup_failure') return 0;
  if (['failure', 'error', 'timed_out', 'action_required'].includes(outcome)) return 1;
  if (['cancelled', 'canceled'].includes(outcome)) return 2;
  if (['in_progress', 'queued', 'pending', 'requested', 'waiting'].includes(outcome)) return 3;
  return 4;
}

// Bounded provider-reported check status, not verified step-level execution or release evidence.
function attentionEvidence(checkRuns, statuses) {
  const items = [
    ...checkRuns.map(run => ({
      source: 'check-run',
      name: run.name,
      outcome: attentionOutcome(run, 'check-run'),
      url: safeEvidenceUrl(run.details_url || run.html_url),
    })),
    ...statuses.map(status => ({
      source: 'commit-status',
      name: status.context,
      outcome: attentionOutcome(status, 'commit-status'),
      url: safeEvidenceUrl(status.target_url),
    })),
  ].filter(item => item.outcome !== 'success')
    .map(item => ({
      ...item,
      name: typeof item.name === 'string' && item.name.trim()
        ? item.name.replace(/[\x00-\x1f\x7f]/g, ' ').trim().slice(0, 120)
        : '(unnamed check)',
    }));
  items.sort((a, b) => attentionPriority(a.outcome) - attentionPriority(b.outcome)
    || a.source.localeCompare(b.source) || a.name.localeCompare(b.name));
  return { attentionChecks: items.slice(0, ATTENTION_LIMIT), attentionTotal: items.length, evidenceComplete: true };
}

function escapeEvidenceLabel(value) {
  return value.replace(/[\r\n\t]/g, ' ').replace(/[\\[\]|<>]/g, '\\$&');
}

/** A read-only recommendation, not an authorization to merge or classify root cause. */
export function diagnoseChecks(checkRuns, statuses, { incomplete = false, notInspected = false, incompleteSource = 'check-runs' } = {}) {
  if (!Array.isArray(checkRuns) || !Array.isArray(statuses)) throw new Error('CI evidence must be arrays');
  if (notInspected) return {
    status: 'not-inspected', category: 'not-inspected', confidence: 'not-observed',
    summary: 'CI evidence was not requested for this PR.',
    nextAction: 'Inspect exact-head checks before making a merge decision.',
    attentionChecks: [], attentionTotal: null, evidenceComplete: false,
  };
  if (incomplete) {
    const source = {
      'check-runs': [
        'Additional check-run pages exist; the observed subset is insufficient.',
        'Retrieve remaining check-run pages before evaluating status.',
      ],
      'commit-status': [
        'Additional commit-status pages exist; the observed subset is insufficient.',
        'Retrieve remaining commit-status pages before evaluating status.',
      ],
      'both': [
        'Additional check-run and commit-status pages exist; the observed subset is insufficient.',
        'Retrieve remaining check-run and commit-status pages before evaluating status.',
      ],
      'invalid-counts': [
        'CI evidence counts are invalid; pagination and completeness cannot be established.',
        'Re-query check-run and commit-status evidence and validate counts before evaluating status.',
      ],
    }[incompleteSource];
    if (!source) throw new Error('Invalid incomplete evidence source');
    return {
      status: 'incomplete', category: 'incomplete-evidence', confidence: 'observed',
      summary: source[0], nextAction: source[1],
      attentionChecks: [], attentionTotal: null, evidenceComplete: false,
    };
  }

  const status = classifyChecks(checkRuns, statuses);
  const has = (...conclusions) => checkRuns.some(run => conclusions.includes(run.conclusion))
    || statuses.some(item => conclusions.includes(item.state));
  const evidence = attentionEvidence(checkRuns, statuses);
  const diagnosis = (category, confidence, summary, nextAction) => ({
    status, category, confidence, summary, nextAction, ...evidence,
  });
  if (has('startup_failure')) return diagnosis('provider-startup', 'observed',
    'Provider reported a job startup failure; executable tests are not proven.',
    'Inspect CI provider, runner admission, and job startup diagnostics before rerunning.');
  if (has('cancelled', 'canceled')) return diagnosis('canceled', 'cause-unverified',
    'A check was canceled; no successful test result can be inferred.',
    'Inspect cancellation and supersession policy, queue state, and exact attempt identity.');
  if (status === 'failed') return diagnosis('execution-failure', 'cause-unverified',
    'A check failed or errored; its underlying cause is not established by status alone.',
    'Inspect the first failing executed step and logs; distinguish application, infrastructure, and timeout failures.');
  if (status === 'pending') return diagnosis('pending', 'cause-unverified',
    'At least one check is not terminal; execution progress is unconfirmed.',
    'Inspect queue age, worker labels, dependencies, and actual runner assignment.');
  if (status === 'no-evidence') return diagnosis('missing-evidence', 'observed',
    'No check runs or commit statuses were returned for this exact head.',
    'Check webhook delivery and required-check configuration; do not infer a pass.');
  if (status === 'incomplete') return diagnosis('nonexecuted-check', 'cause-unverified',
    'Checks contain skipped, neutral, or otherwise non-success conclusions.',
    'Inspect which required gates executed and why others did not run.');
  return diagnosis('observed-success', 'observed-only',
    'All observed check outcomes are successful, without proof of required gate coverage.',
    'Verify required contexts, executable steps, review, and branch protection independently.');
}

function stale(pr, now, staleDays) {
  const updated = Date.parse(pr.updated_at);
  if (!Number.isFinite(updated)) throw new Error(`Invalid updated_at for PR #${pr.number}`);
  return now.getTime() - updated >= staleDays * DAY_MS;
}

export function reportForRepository(repo, recent, { now = new Date(), staleDays = 3, allOpen = null } = {}) {
  const open = allOpen ?? recent.filter(p => p.state === 'open');
  const counts = {
    created: recent.length,
    merged: recent.filter(p => Boolean(p.merged_at)).length,
    open: recent.filter(p => p.state === 'open').length,
    draft: recent.filter(p => p.state === 'open' && p.draft).length,
    closedUnmerged: recent.filter(p => p.state === 'closed' && !p.merged_at).length,
    staleOpen: recent.filter(p => p.state === 'open' && stale(p, now, staleDays)).length,
  };
  const inventory = {
    open: open.length,
    draft: open.filter(p => p.draft).length,
    stale: open.filter(p => stale(p, now, staleDays)).length,
  };
  const priority = open.slice().sort((a, b) => Number(a.draft) - Number(b.draft)
    || Date.parse(a.updated_at) - Date.parse(b.updated_at)
    || a.number - b.number).map(pr => ({
    number: pr.number, draft: Boolean(pr.draft), url: pr.html_url,
    head: pr.head.sha, updatedAt: pr.updated_at, ci: 'not-inspected',
    ciDiagnosis: diagnoseChecks([], [], { notInspected: true }),
  }));
  return { repo, counts, inventory, priority };
}

async function getEvidence(repo, pr, getJson) {
  const base = `/repos/${repo}/commits/${encodeURIComponent(pr.head)}`;
  const checkRuns = await getJson(`${base}/check-runs?per_page=100`);
  const statuses = await getJson(`${base}/status?per_page=100`);
  if (!Array.isArray(checkRuns?.check_runs) || !Array.isArray(statuses?.statuses)) {
    throw new Error(`Incomplete check/status evidence for ${repo} #${pr.number}`);
  }
  const invalidCounts = !Number.isSafeInteger(checkRuns.total_count)
    || !Number.isSafeInteger(statuses.total_count)
    || checkRuns.total_count < checkRuns.check_runs.length
    || statuses.total_count < statuses.statuses.length;
  const moreCheckRuns = checkRuns.total_count > checkRuns.check_runs.length;
  const moreStatuses = statuses.total_count > statuses.statuses.length;
  if (invalidCounts || moreCheckRuns || moreStatuses) {
    const incompleteSource = invalidCounts ? 'invalid-counts'
      : moreCheckRuns && moreStatuses ? 'both'
        : moreCheckRuns ? 'check-runs' : 'commit-status';
    return diagnoseChecks(checkRuns.check_runs, statuses.statuses, { incomplete: true, incompleteSource });
  }
  return diagnoseChecks(checkRuns.check_runs, statuses.statuses);
}

// Operator-nominated, exact-head successor planning. Never cancels checks,
// removes PRs, changes draft state, or grants merge authority.
export async function planSuccessorAdvisory(repo, inventory, nominations, compare) {
  validateRepositories(repo);
  if (repo.includes(',') || !Array.isArray(inventory) || !Array.isArray(nominations)
      || nominations.length > 100 || typeof compare !== 'function') {
    throw new Error('Invalid successor advisory inputs');
  }
  const validNumber = n => Number.isSafeInteger(n) && n > 0;
  const validHead = h => typeof h === 'string' && /^[a-f0-9]{40}$/.test(h);
  const heads = new Map();
  for (const item of inventory) {
    if (!validNumber(item?.number) || heads.has(item.number)) throw new Error('Invalid or duplicate inventory identity');
    heads.set(item.number, item.head);
  }
  const predecessors = new Set();
  const successors = new Set();
  for (const n of nominations) {
    if (!validNumber(n?.predecessor) || !validNumber(n.successor)
        || !validHead(n.predecessorHead) || !validHead(n.successorHead)
        || n.predecessor === n.successor || predecessors.has(n.predecessor)) {
      throw new Error('Invalid or ambiguous successor nomination');
    }
    predecessors.add(n.predecessor);
    successors.add(n.successor);
  }
  if ([...predecessors].some(n => successors.has(n))) throw new Error('Ambiguous successor chain: nominate final candidate directly');
  const result = [];
  for (const n of nominations) {
    let action = 'keep';
    if (heads.get(n.predecessor) === n.predecessorHead
        && heads.get(n.successor) === n.successorHead
        && n.predecessorHead !== n.successorHead) {
      try {
        const evidence = await compare(repo, n.predecessorHead, n.successorHead);
        if (evidence?.status === 'ahead' && evidence.behind_by === 0
            && Number.isSafeInteger(evidence.ahead_by) && evidence.ahead_by > 0
            && evidence.merge_base_commit?.sha === n.predecessorHead) action = 'defer-discretionary';
      } catch {
        // An unavailable or incomplete comparison cannot suppress work.
      }
    }
    result.push({ predecessor: n.predecessor, successor: n.successor, action, requiredChecks: 'unchanged' });
  }
  return result;
}

export async function collectPortfolio(repos, getJson, { now = new Date(), days = 7, staleDays = 3, maxPages = 20, inspect = 5, successorNominations = null } = {}) {
  if (successorNominations !== null && (typeof successorNominations !== 'object'
      || Array.isArray(successorNominations)
      || Object.keys(successorNominations).some(repo => !repos.includes(repo)))) {
    throw new Error('Successor nomination scope differs from requested repositories');
  }
  const since = new Date(now.getTime() - days * DAY_MS);
  const reports = [];
  for (const repo of repos) {
    // Both queries must complete. Incomplete pages are fatal, never silently undercounted.
    const recent = await listRecentPulls(repo, getJson, { since, maxPages });
    const allOpen = await listOpenPulls(repo, getJson, { maxPages });
    const report = reportForRepository(repo, recent, { allOpen, now, staleDays });
    for (const pr of report.priority.slice(0, inspect)) {
      const diagnosis = await getEvidence(repo, pr, getJson);
      pr.ci = diagnosis.status;
      pr.ciDiagnosis = diagnosis;
    }
    if (successorNominations !== null) {
      const nominations = Object.hasOwn(successorNominations, repo) ? successorNominations[repo] : [];
      report.successorAdvisory = await planSuccessorAdvisory(repo, report.priority, nominations,
        (repository, from, to) => getJson(`/repos/${repository}/compare/${from}...${to}`));
      // Re-read only nominated PR identities after comparison. An unavailable,
      // closed or changed PR cannot be a basis for deferring qualification.
      const verified = new Map();
      for (const row of report.successorAdvisory) {
        if (row.action !== 'defer-discretionary') continue;
        for (const number of [row.predecessor, row.successor]) {
          if (verified.has(number)) continue;
          const expected = report.priority.find(pr => pr.number === number);
          let unchanged = false;
          try {
            const actual = await getJson(`/repos/${repo}/pulls/${number}`);
            unchanged = actual?.number === number && actual.state === 'open'
              && actual.head?.sha === expected?.head;
          } catch {
            // Read failure is an unknown observation, not permission to defer.
          }
          verified.set(number, unchanged);
        }
        if (!verified.get(row.predecessor) || !verified.get(row.successor)) row.action = 'keep';
      }
    }
    reports.push(report);
  }
  return { generatedAt: now.toISOString(), since: since.toISOString(),
    caveat: 'Read-only snapshot, checks are advisory. Passing observed checks do not certify required contexts, reviews, merged state, or deployment.',
    reports };
}

export function formatMarkdown(data, { show = 10 } = {}) {
  const lines = [
    '# PR integration queue',
    `Snapshot: ${data.generatedAt}. Creation cohort since ${data.since}.`,
    `**Evidence limitation:** ${data.caveat}`,
    '',
    '| Repository | Created in cohort | Merged | Open in cohort | Closed unmerged | All open | Draft open | Stale open |',
    '|---|---:|---:|---:|---:|---:|---:|---:|',
  ];
  for (const r of data.reports) {
    lines.push(`| ${r.repo} | ${r.counts.created} | ${r.counts.merged} | ${r.counts.open} | ${r.counts.closedUnmerged} | ${r.inventory.open} | ${r.inventory.draft} | ${r.inventory.stale} |`);
  }
  lines.push('');
  for (const r of data.reports) {
    lines.push(`## ${r.repo}`, 'Priority queue (non-draft first, then oldest updates). No merge authorization implied.', '');
    for (const p of r.priority.slice(0, show)) {
      lines.push(`- [#${p.number}](${p.url}) ${p.draft ? 'draft' : 'review'} | updated ${p.updatedAt} | head \`${p.head.slice(0,12)}\` | CI: ${p.ci} | Diagnosis: ${p.ciDiagnosis.category} | Next: ${p.ciDiagnosis.nextAction}`);
      if (p.ciDiagnosis.attentionChecks?.length) {
        const checks = p.ciDiagnosis.attentionChecks.map(check => {
          const label = escapeEvidenceLabel(check.name);
          const outcome = escapeEvidenceLabel(check.outcome);
          const checkLabel = `${label} (${outcome})`;
          return check.url ? `[${checkLabel}](<${check.url}>)` : checkLabel;
        });
        const extra = p.ciDiagnosis.attentionTotal - p.ciDiagnosis.attentionChecks.length;
        lines.push(`  Attention checks: ${checks.join('; ')}${extra > 0 ? `; ${extra} more` : ''} (observed check statuses only; no root cause proven)`);
      }
    }
    if (r.successorAdvisory?.length) {
      lines.push('', 'Exact-head successor advisory (discretionary scheduling only; required checks unchanged):');
      for (const a of r.successorAdvisory) {
        lines.push(`- #${a.predecessor} → #${a.successor}: ${a.action}`);
      }
    }
    if (!r.priority.length) lines.push('No open PRs.');
    lines.push('');
  }
  return lines.join('\n');
}

async function apiGet(path) {
  const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
  const response = await fetch(`https://api.github.com${path}`, {
    headers: {
      Accept: 'application/vnd.github+json',
      'X-GitHub-Api-Version': '2022-11-28',
      'User-Agent': 'dev-plane-pr-queue-report',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    signal: AbortSignal.timeout(20000),
  });
  if (!response.ok) throw new Error(`GitHub API HTTP ${response.status} for ${path} (no partial report emitted)`);
  return response.json();
}

function positiveNumber(value, key, { allowZero = false } = {}) {
  const n = Number(value);
  if (!Number.isSafeInteger(n) || n < (allowZero ? 0 : 1)) throw new Error(`Invalid ${key}`);
  return n;
}

// The file is an explicit operator input, never an instruction from PR text.
async function readSuccessorNominations(path) {
  let fd;
  try {
    fd = await open(path, constants.O_RDONLY | constants.O_NONBLOCK);
    const stat = await fd.stat();
    if (!stat.isFile() || stat.size > 65536) throw new Error('unsupported file');
    const buf = Buffer.alloc(65537);
    let total = 0;
    while (total < buf.length) {
      const {bytesRead} = await fd.read(buf, total, buf.length - total, null);
      if (bytesRead === 0) break;
      total += bytesRead;
    }
    if (total > 65536) throw new Error('oversized file');
    const value = JSON.parse(buf.subarray(0,total).toString('utf8'));
    if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('invalid object');
    return value;
  } catch {
    throw new Error('Invalid successor nomination file');
  } finally {
    if (fd) await fd.close();
  }
}

async function main(argv) {
  const opts = {};
  for (let i = 0; i < argv.length; i++) {
    const k = argv[i];
    if (!['--repos', '--days', '--stale-days', '--max-pages', '--inspect', '--show', '--format', '--successor-nominations'].includes(k) || !argv[i + 1]) {
      throw new Error(`Invalid argument ${k}; expected --repos/--days/--stale-days/--max-pages/--inspect/--show/--format/--successor-nominations followed by value`);
    }
    opts[k] = argv[++i];
  }
  const repos = validateRepositories(opts['--repos'] ?? DEFAULT_REPOS);
  const days = positiveNumber(opts['--days'] ?? 7, 'days');
  const staleDays = positiveNumber(opts['--stale-days'] ?? 3, 'stale-days');
  const maxPages = positiveNumber(opts['--max-pages'] ?? 20, 'max-pages');
  const inspect = positiveNumber(opts['--inspect'] ?? 5, 'inspect', { allowZero: true });
  const show = positiveNumber(opts['--show'] ?? 10, 'show', { allowZero: true });
  const format = opts['--format'] ?? 'markdown';
  if (!['markdown', 'json'].includes(format)) throw new Error('Format must be markdown or json');
  const successorNominations = opts['--successor-nominations']
    ? await readSuccessorNominations(opts['--successor-nominations']) : null;
  const data = await collectPortfolio(repos, apiGet, { days, staleDays, maxPages, inspect, successorNominations });
  process.stdout.write((format === 'json' ? JSON.stringify(data, null, 2) : formatMarkdown(data, { show })) + '\n');
}

if (process.argv[1] && import.meta.url === new URL(`file://${process.argv[1]}`).href) {
  main(process.argv.slice(2)).catch(err => {
    process.stderr.write(`PR queue report failed: ${err.message}\n`);
    process.exitCode = 1;
  });
}
