import assert from 'node:assert/strict';
import test from 'node:test';
import {
  classifyChecks,
  diagnoseChecks,
  collectPortfolio,
  formatMarkdown,
  listRecentPulls,
  reportForRepository,
  validateRepositories,
} from './pr-queue-report.mjs';

const PR = (number, state, draft, created_at, extra = {}) => ({
  number, state, draft, created_at,
  updated_at: created_at,
  merged_at: null,
  html_url: `https://github.com/acme/a/pull/${number}`,
  head: { sha: `sha-${number}` },
  ...extra,
});
const now = new Date('2026-10-18T12:00:00Z');

test('classifies a cohort without mistaking open drafts or abandoned PRs for delivered changes', () => {
  const pulls = [
    PR(1, 'open', true, '2026-10-11T12:00:00Z'),
    PR(2, 'open', false, '2026-10-14T12:00:00Z'),
    PR(3, 'closed', false, '2026-10-15T12:00:00Z', { merged_at: '2026-10-16T12:00:00Z' }),
    PR(4, 'closed', false, '2026-10-16T12:00:00Z'),
  ];
  const r = reportForRepository('acme/a', pulls, { now, staleDays: 3 });
  assert.deepEqual(r.counts, { created: 4, merged: 1, open: 2, draft: 1, closedUnmerged: 1, staleOpen: 2 });
  assert.deepEqual(r.priority.map(p => p.number), [2, 1]);
  assert.equal(r.priority[0].ci, 'not-inspected');
});

test('missing check runs and statuses are not reported as passing', () => {
  assert.equal(classifyChecks([], []), 'no-evidence');
  assert.equal(classifyChecks([{ status: 'in_progress', conclusion: null }], []), 'pending');
  assert.equal(classifyChecks([{ status: 'completed', conclusion: 'failure' }], []), 'failed');
  assert.equal(classifyChecks([{ status: 'completed', conclusion: 'success' }], [{ state: 'failure' }]), 'failed');
  assert.equal(classifyChecks([{ status: 'completed', conclusion: 'success' }], []), 'passing-observed-only');
  assert.equal(classifyChecks([], [{ state: 'success' }]), 'passing-observed-only');
  assert.equal(classifyChecks([{ status: 'completed', conclusion: 'skipped' }], []), 'incomplete');
});

test('pagination continues past 100 pulls and stops on older rows', async () => {
  const first = Array.from({ length: 100 }, (_, i) => PR(i + 1, 'open', true, '2026-10-17T12:00:00Z'));
  const second = [PR(101, 'open', false, '2026-10-13T12:00:00Z'), PR(102, 'open', false, '2026-10-01T12:00:00Z')];
  const requested = [];
  const pulls = await listRecentPulls('acme/a', async p => { requested.push(p); return requested.length === 1 ? first : second; }, { since: new Date('2026-10-11T00:00:00Z'), maxPages: 3 });
  assert.equal(pulls.length, 101);
  assert.equal(requested.length, 2);
});

test('pagination fails closed when max page cap could hide cohort PRs', async () => {
  await assert.rejects(listRecentPulls('acme/a', async () => Array.from({ length: 100 }, (_, i) => PR(i + 1, 'open', true, '2026-10-17T12:00:00Z')), { since: new Date('2026-10-11T00:00:00Z'), maxPages: 1 }), /incomplete/);
});

test('invalid repository inputs are rejected before network access', () => {
  assert.deepEqual(validateRepositories('acme/a,other/b'), ['acme/a', 'other/b']);
  assert.throws(() => validateRepositories('acme/a,https://example.com'), /Invalid repository/);
  assert.throws(() => validateRepositories('acme/a,acme/a'), /Duplicate repository/);
});

test('repository report can account for old open PRs outside the creation cohort', () => {
  const recent = [PR(7, 'closed', false, '2026-10-17T12:00:00Z', { merged_at: '2026-10-17T12:01:00Z' })];
  const allOpen = [PR(3, 'open', true, '2026-09-01T12:00:00Z'), PR(5, 'open', false, '2026-10-15T12:00:00Z')];
  const r = reportForRepository('acme/a', recent, { now, staleDays: 3, allOpen });
  assert.equal(r.counts.created, 1);
  assert.equal(r.counts.merged, 1);
  assert.equal(r.inventory.open, 2);
  assert.equal(r.inventory.draft, 1);
  assert.equal(r.inventory.stale, 2);
  assert.deepEqual(r.priority.map(p => p.number), [5, 3]);
});

test('rejects dot segments and invalid GitHub owner names rather than rewriting API paths', () => {
  assert.throws(() => validateRepositories('../..'), /Invalid repository/);
  assert.throws(() => validateRepositories('acme/..'), /Invalid repository/);
  assert.throws(() => validateRepositories('-acme/myrepo'), /Invalid repository/);
});

test('portfolio report inspects exact-head CI only for selected work and labels green as advisory', async () => {
  const visited = [];
  const getJson = async path => {
    visited.push(path);
    if (path.includes('state=all')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
    if (path.includes('state=open')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
    if (path.includes('/check-runs')) return { total_count: 1, check_runs: [{ status: 'completed', conclusion: 'success' }] };
    if (path.includes('/status?per_page=100')) return { total_count: 0, statuses: [] };
    throw new Error('unexpected path ' + path);
  };
  const data = await collectPortfolio(['acme/a'], getJson, { now, inspect: 1 });
  assert.equal(data.reports[0].priority[0].ci, 'passing-observed-only');
  assert(visited.some(p => p.includes('/commits/sha-1/check-runs')));
  const md = formatMarkdown(data);
  assert.match(md, /Passing observed checks do not certify required contexts/i);
  assert.match(md, /passing-observed-only/);
});

test('GitHub evidence fetch failure does not emit a partial success report', async () => {
  const getJson = async path => {
    if (path.includes('/pulls?')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
    throw new Error('GitHub API HTTP 403');
  };
  await assert.rejects(collectPortfolio(['acme/a'], getJson, { now, inspect: 1 }), /403/);
});

test('more than one page of check runs cannot be misrepresented as passing', async () => {
  const getJson = async path => {
    if (path.includes('/pulls?')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
    if (path.includes('/check-runs')) return { total_count: 101, check_runs: [{ status: 'completed', conclusion: 'success' }] };
    return { total_count: 0, statuses: [] };
  };
  const data = await collectPortfolio(['acme/a'], getJson, { now, inspect: 1 });
  assert.equal(data.reports[0].priority[0].ci, 'incomplete');
});


test('diagnosis differentiates provider startup failure from failed application tests', () => {
  const d = diagnoseChecks([{ name: 'Build', status: 'completed', conclusion: 'startup_failure' }], []);
  assert.equal(d.status, 'failed');
  assert.equal(d.category, 'provider-startup');
  assert.equal(d.confidence, 'observed');
  assert.match(d.nextAction, /runner|provider|admission/i);
  assert.doesNotMatch(d.summary, /application bug/i);
});

test('diagnosis reports canceled, pending, and execution failures without guessing root causes', () => {
  assert.equal(diagnoseChecks([{ status: 'completed', conclusion: 'cancelled' }], []).category, 'canceled');
  assert.equal(diagnoseChecks([], [{ state: 'pending' }]).category, 'pending');
  const failure = diagnoseChecks([{ status: 'completed', conclusion: 'failure' }], []);
  assert.equal(failure.category, 'execution-failure');
  assert.match(failure.nextAction, /first failing.*log/i);
  assert.equal(failure.confidence, 'cause-unverified');
});

test('diagnosis never interprets skipped checks, missing evidence, or success as merge authorization', () => {
  assert.equal(diagnoseChecks([{ status: 'completed', conclusion: 'skipped' }], []).category, 'nonexecuted-check');
  assert.equal(diagnoseChecks([], []).category, 'missing-evidence');
  const success = diagnoseChecks([{ status: 'completed', conclusion: 'success' }], [{ state: 'success' }]);
  assert.equal(success.status, 'passing-observed-only');
  assert.match(success.nextAction, /required contexts/i);
});

test('portfolio JSON and Markdown expose fail-closed CI diagnosis for truncated check evidence', async () => {
  const getJson = async path => {
    if (path.includes('/pulls?')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
    if (path.includes('/check-runs')) return { total_count: 101, check_runs: [{ status: 'completed', conclusion: 'success' }] };
    return { total_count: 0, statuses: [] };
  };
  const report = await collectPortfolio(['acme/a'], getJson, { now, inspect: 1 });
  const pr = report.reports[0].priority[0];
  assert.equal(pr.ci, 'incomplete');
  assert.equal(pr.ciDiagnosis.category, 'incomplete-evidence');
  assert.match(pr.ciDiagnosis.nextAction, /pagination|remaining/i);
  assert.match(formatMarkdown(report), /incomplete-evidence/);
});

test('uninspected PRs remain explicitly unknown and do not claim CI coverage', async () => {
  const getJson = async path => {
    if (path.includes('/pulls?')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
    throw new Error(`CI must not be called: ${path}`);
  };
  const data = await collectPortfolio(['acme/a'], getJson, { now, inspect: 0 });
  const pr = data.reports[0].priority[0];
  assert.equal(pr.ci, 'not-inspected');
  assert.equal(pr.ciDiagnosis.category, 'not-inspected');
});

test('CI diagnosis includes bounded, evidence-linked attention checks rather than inferred root causes', () => {
  const d = diagnoseChecks([
    { name: 'unit', status: 'completed', conclusion: 'success', details_url: 'https://github.com/acme/a/runs/1' },
    { name: 'compile', status: 'completed', conclusion: 'failure', details_url: 'https://github.com/acme/a/runs/2' },
    { name: 'build / runner', status: 'completed', conclusion: 'startup_failure', details_url: 'https://github.com/acme/a/runs/3' },
  ], [
    { context: 'woodpecker', state: 'failure', target_url: 'https://ci.example.test/pipelines/4' },
  ]);
  assert.equal(d.category, 'provider-startup');
  assert.deepEqual(d.attentionChecks, [
    { source: 'check-run', name: 'build / runner', outcome: 'startup_failure', url: 'https://github.com/acme/a/runs/3' },
    { source: 'check-run', name: 'compile', outcome: 'failure', url: 'https://github.com/acme/a/runs/2' },
    { source: 'commit-status', name: 'woodpecker', outcome: 'failure', url: 'https://ci.example.test/pipelines/4' },
  ]);
  assert.equal(d.attentionTotal, 3);
  assert.equal(d.evidenceComplete, true);
});

test('CI attention links discard unsafe URLs, bound the list, and preserve incomplete evidence', () => {
  const runs = Array.from({ length: 8 }, (_, i) => ({
    name: i === 0 ? 'bad ] link | name' : 'failed check ' + i,
    status: 'completed',
    conclusion: 'failure',
    details_url: i === 0 ? 'javascript:alert(1)' : 'https://github.com/acme/a/runs/' + i,
  }));
  const complete = diagnoseChecks(runs, []);
  assert.equal(complete.attentionTotal, 8);
  assert.equal(complete.attentionChecks.length, 5);
  assert.equal(complete.attentionChecks[0].url, null);
  assert.equal(complete.attentionChecks[0].name, 'bad ] link | name');
  const incomplete = diagnoseChecks(runs, [], { incomplete: true });
  assert.deepEqual(incomplete.attentionChecks, []);
  assert.equal(incomplete.attentionTotal, null);
  assert.equal(incomplete.evidenceComplete, false);
  assert.equal(diagnoseChecks([], [], { notInspected: true }).evidenceComplete, false);
  const markdown = formatMarkdown({
    generatedAt: now.toISOString(), since: now.toISOString(), caveat: 'Advisory only',
    reports: [{
      repo: 'acme/a', counts: { created: 1, merged: 0, open: 1, closedUnmerged: 0 },
      inventory: { open: 1, draft: 0, stale: 0 },
      priority: [{
        number: 1, url: 'https://github.com/acme/a/pull/1', draft: false,
        updatedAt: now.toISOString(), head: 'sha-1', ci: 'failed',
        ciDiagnosis: complete,
      }],
    }],
  });
  assert.match(markdown, /Attention checks:/);
  assert.doesNotMatch(markdown, /javascript:alert/);
  assert.match(markdown, /bad \\] link \\| name/);
  assert.match(markdown, /3 more/);
});


test('commit-status pagination or missing total_count cannot produce observed green', async () => {
  const getJson = async path => {
    if (path.includes('/pulls?')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
    if (path.includes('/check-runs')) return { total_count: 1, check_runs: [{ status: 'completed', conclusion: 'success' }] };
    if (path.includes('/status')) return { total_count: 2, statuses: [{ context: 'passing', state: 'success' }] };
    throw Error('unexpected path ' + path);
  };
  const data = await collectPortfolio(['acme/a'], getJson, { now, inspect: 1 });
  assert.equal(data.reports[0].priority[0].ci, 'incomplete');
  assert.equal(data.reports[0].priority[0].ciDiagnosis.evidenceComplete, false);
});

test('incomplete evidence guidance identifies commit-status pagination, check-run pagination and invalid counts', async () => {
  const fetchDiagnosis = async (checkTotal, statusTotal) => {
    const getJson = async path => {
      if (path.includes('/pulls?')) return [PR(1, 'open', false, '2026-10-17T12:00:00Z')];
      if (path.includes('/check-runs')) return {
        total_count: checkTotal,
        check_runs: [{ status: 'completed', conclusion: 'success' }],
      };
      if (path.includes('/status')) return {
        total_count: statusTotal,
        statuses: [{ context: 'passing', state: 'success' }],
      };
      throw Error('unexpected path ' + path);
    };
    const data = await collectPortfolio(['acme/a'], getJson, { now, inspect: 1 });
    return data.reports[0].priority[0].ciDiagnosis;
  };
  const statusTruncated = await fetchDiagnosis(1, 3);
  assert.equal(statusTruncated.category, 'incomplete-evidence');
  assert.match(statusTruncated.nextAction, /commit.status/i);
  assert.doesNotMatch(statusTruncated.nextAction, /check.run pages/i);

  const checkTruncated = await fetchDiagnosis(2, 1);
  assert.match(checkTruncated.nextAction, /check.run/i);
  assert.doesNotMatch(checkTruncated.nextAction, /commit.status pages/i);

  const invalidCount = await fetchDiagnosis(1, -1);
  assert.equal(invalidCount.evidenceComplete, false);
  assert.match(invalidCount.summary, /invalid/i);
  assert.doesNotMatch(invalidCount.summary, /additional .*pages exist/i);

  const bothTruncated = await fetchDiagnosis(2, 3);
  assert.match(bothTruncated.nextAction, /check.run/i);
  assert.match(bothTruncated.nextAction, /commit.status/i);
});

// A trusted operator nomination is advisory, never permission to cancel a check.
test('exact nominated successor defers only discretionary predecessor qualification', async () => {
  const { planSuccessorAdvisory } = await import('./pr-queue-report.mjs');
  const head = 'a'.repeat(40), successor = 'b'.repeat(40);
  const inventory = [{ number: 1, head }, { number: 2, head: successor }];
  const nominations = [{ predecessor: 1, predecessorHead: head, successor: 2, successorHead: successor }];
  const result = await planSuccessorAdvisory('acme/a', inventory, nominations, async (repo, from, to) => {
    assert.deepEqual([repo, from, to], ['acme/a', head, successor]);
    return { status: 'ahead', behind_by: 0, ahead_by: 1, merge_base_commit: { sha: head } };
  });
  assert.deepEqual(result, [{ predecessor: 1, successor: 2, action: 'defer-discretionary', requiredChecks: 'unchanged' }]);
});

test('stale head, missing successor, equal head and diverged ancestry cannot defer work', async () => {
  const { planSuccessorAdvisory } = await import('./pr-queue-report.mjs');
  const a = 'a'.repeat(40), b = 'b'.repeat(40), c = 'c'.repeat(40);
  const good = { predecessor: 1, predecessorHead: a, successor: 2, successorHead: b };
  const verify = async () => ({status:'diverged', behind_by: 1, ahead_by: 1, merge_base_commit:{sha:c}});
  for (const inventory of [[{number:1,head:c},{number:2,head:b}], [{number:1,head:a}], [{number:1,head:a},{number:2,head:b}]]) {
    const result = await planSuccessorAdvisory('acme/a', inventory, [good], verify);
    assert.equal(result[0].action, 'keep');
  }
  const equal = {...good, successorHead:a};
  assert.equal((await planSuccessorAdvisory('acme/a',[{number:1,head:a},{number:2,head:a}],[equal],verify))[0].action,'keep');
});

test('ambiguous nominations and chains are rejected rather than hiding candidates', async () => {
  const { planSuccessorAdvisory } = await import('./pr-queue-report.mjs');
  const a = 'a'.repeat(40), b = 'b'.repeat(40), c = 'c'.repeat(40);
  const inventory = [{number:1,head:a},{number:2,head:b},{number:3,head:c}];
  const ab = {predecessor:1,predecessorHead:a,successor:2,successorHead:b};
  const ac = {predecessor:1,predecessorHead:a,successor:3,successorHead:c};
  const bc = {predecessor:2,predecessorHead:b,successor:3,successorHead:c};
  for (const nominations of [[ab,ac],[ab,bc]]) {
    await assert.rejects(planSuccessorAdvisory('acme/a',inventory,nominations,async()=>{throw Error('must not query')}), /ambiguous|chain/i);
  }
});

test('unknown comparison and forged merge-base evidence fail closed', async () => {
  const { planSuccessorAdvisory } = await import('./pr-queue-report.mjs');
  const a = 'a'.repeat(40), b = 'b'.repeat(40);
  const inventory = [{number:1,head:a},{number:2,head:b}];
  const n = [{predecessor:1,predecessorHead:a,successor:2,successorHead:b}];
  for (const verify of [async()=>{throw Error('unavailable')},async()=>({status:'ahead',ahead_by:1,behind_by:0,merge_base_commit:{sha:b}}),async()=>null]) {
    assert.equal((await planSuccessorAdvisory('acme/a',inventory,n,verify))[0].action,'keep');
  }
});

test('portfolio advisory keeps required checks and inventory intact', async () => {
  const a = 'a'.repeat(40), b = 'b'.repeat(40);
  const pulls = [
    PR(1,'open',true,'2026-10-17T12:00:00Z',{head:{sha:a}}),
    PR(2,'open',true,'2026-10-17T12:00:00Z',{head:{sha:b}}),
  ];
  const get = async path => {
    if (path.includes('/compare/')) return {status:'ahead',behind_by:0,ahead_by:1,merge_base_commit:{sha:a}};
    if (path.includes('/pulls?')) return pulls;
    if (path.endsWith('/pulls/1')) return pulls[0];
    if (path.endsWith('/pulls/2')) return pulls[1];
    if (path.includes('/check-runs')) return {total_count:1,check_runs:[{name:'required',status:'completed',conclusion:'failure'}]};
    if (path.endsWith('/status?per_page=100')) return {total_count:0,statuses:[]};
    throw Error('unexpected path');
  };
  const nominations = {'acme/a':[{predecessor:1,predecessorHead:a,successor:2,successorHead:b}]};
  const r = await collectPortfolio(['acme/a'],get,{now,inspect:2,successorNominations:nominations});
  assert.equal(r.reports[0].inventory.open,2);
  assert.equal(r.reports[0].priority.length,2);
  assert.equal(r.reports[0].priority[0].ci,'failed');
  assert.equal(r.reports[0].successorAdvisory[0].action,'defer-discretionary');
  assert.match(formatMarkdown(r),/required checks unchanged/);
});

test('portfolio rejects nominations outside the requested repositories', async () => {
  await assert.rejects(collectPortfolio(['acme/a'],async()=>{throw Error('must not query')},{
    now,successorNominations:{'other/b':[]}
  }), /nomination.*scope/i);
});

test('CLI accepts an explicit local nomination file and rejects invalid JSON before network access', async () => {
  const {spawnSync} = await import('node:child_process');
  const {mkdtempSync,writeFileSync,rmSync} = await import('node:fs');
  const {tmpdir} = await import('node:os');
  const {join} = await import('node:path');
  const {fileURLToPath} = await import('node:url');
  const d = mkdtempSync(join(tmpdir(),'pr-nominations-'));
  try {
    const file = join(d,'invalid.json');
    writeFileSync(file,'{broken');
    const run = spawnSync(process.execPath,[fileURLToPath(new URL('./pr-queue-report.mjs',import.meta.url)),
      '--repos','acme/a','--successor-nominations',file],{encoding:'utf8',timeout:3000});
    assert.equal(run.status,1);
    assert.match(run.stderr,/Invalid successor nomination file/);
    assert.equal(run.stdout,'');
  } finally { rmSync(d,{recursive:true,force:true}); }
});

test('CLI rejects a named pipe promptly instead of blocking on open', async () => {
  if (process.platform !== 'linux') return;
  const {spawnSync} = await import('node:child_process');
  const {mkdtempSync,rmSync} = await import('node:fs');
  const {tmpdir} = await import('node:os');
  const {join} = await import('node:path');
  const {fileURLToPath} = await import('node:url');
  const d = mkdtempSync(join(tmpdir(),'pr-fifo-'));
  try {
    const f = join(d,'fifo');
    assert.equal(spawnSync('mkfifo',[f]).status,0);
    const run=spawnSync(process.execPath,[fileURLToPath(new URL('./pr-queue-report.mjs',import.meta.url)),
      '--repos','acme/a','--successor-nominations',f],{encoding:'utf8',timeout:1500});
    assert.equal(run.error,undefined);
    assert.equal(run.status,1);
    assert.match(run.stderr,/Invalid successor nomination file/);
  } finally {rmSync(d,{recursive:true,force:true});}
});

test('portfolio invalidates advisory when a nominated head changes after comparison', async () => {
  const a='a'.repeat(40), b='b'.repeat(40), c='c'.repeat(40);
  const p1=PR(1,'open',true,'2026-10-17T12:00:00Z',{head:{sha:a}});
  const p2=PR(2,'open',true,'2026-10-17T12:00:00Z',{head:{sha:b}});
  const get=async path=>{
    if(path.includes('/pulls?')) return [p1,p2];
    if(path.includes('/compare/')) return {status:'ahead',ahead_by:1,behind_by:0,merge_base_commit:{sha:a}};
    if(path.endsWith('/pulls/1')) return p1;
    if(path.endsWith('/pulls/2')) return {...p2,head:{sha:c}};
    throw Error('unexpected path');
  };
  const r=await collectPortfolio(['acme/a'],get,{now,inspect:0,successorNominations:{'acme/a':[
    {predecessor:1,predecessorHead:a,successor:2,successorHead:b}
  ]}});
  assert.equal(r.reports[0].successorAdvisory[0].action,'keep');
});

test('portfolio fails closed when exact nominated PR revalidation is unavailable', async () => {
  const a='a'.repeat(40), b='b'.repeat(40);
  const pulls=[PR(1,'open',true,'2026-10-17T12:00:00Z',{head:{sha:a}}),
    PR(2,'open',true,'2026-10-17T12:00:00Z',{head:{sha:b}})];
  const get=async path=>{
    if(path.includes('/pulls?')) return pulls;
    if(path.includes('/compare/')) return {status:'ahead',ahead_by:1,behind_by:0,merge_base_commit:{sha:a}};
    throw Error('unavailable');
  };
  const r=await collectPortfolio(['acme/a'],get,{now,inspect:0,successorNominations:{'acme/a':[
    {predecessor:1,predecessorHead:a,successor:2,successorHead:b}
  ]}});
  assert.equal(r.reports[0].successorAdvisory[0].action,'keep');
});
