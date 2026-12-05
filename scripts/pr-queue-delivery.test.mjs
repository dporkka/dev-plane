import assert from 'node:assert/strict';
import test from 'node:test';
import {collectPortfolio, formatMarkdown} from './pr-queue-report.mjs';

const now = new Date('2026-12-04T00:00:00Z');
const row = {number:7,state:'closed',created_at:'2026-11-01T00:00:00Z',updated_at:'2026-12-02T00:00:00Z',merged_at:'2026-12-02T00:00:00Z'};
test('opt-in delivery counts historical PRs independently of creation cohort and labels both metrics', async () => {
  const paths = [];
  const data = await collectPortfolio(['acme/app'], async path => {
    paths.push(path);
    return path.includes('state=closed') ? [row] : [];
  }, {now,days:3,inspect:0,delivery:true});
  assert.equal(data.reports[0].counts.merged,0);
  assert.equal(data.reports[0].delivery.merged,1);
  assert.equal(data.reports[0].delivery.leadTimeHours.p50,744);
  assert.equal(data.reports[0].delivery.since,data.since);
  assert.equal(data.reports[0].delivery.until,data.generatedAt);
  assert.ok(paths.some(p=>p.includes('state=closed')));
  assert.match(formatMarkdown(data),/Observed merge events/);
  assert.match(formatMarkdown(data),/not deployments/);
});
test('default does not request closed inventory; missing evidence is not reported as zero', async () => {
  const data = await collectPortfolio(['acme/app'], async path => {
    assert.ok(!path.includes('state=closed')); return [];
  }, {now,inspect:0});
  assert.equal(data.reports[0].delivery,undefined);
  assert.doesNotMatch(formatMarkdown(data),/Observed merge events/);
});
test('delivery errors abort the entire report instead of displaying partial totals', async () => {
  await assert.rejects(collectPortfolio(['acme/app'], async path=>{
    if(path.includes('state=closed')) throw new Error('closed inventory unavailable');
    return [];
  },{now,inspect:0,delivery:true}),/closed inventory unavailable/);
});

test('delivery and exact-head successor advisory coexist without suppressing checks', async () => {
  const a='a'.repeat(40), b='b'.repeat(40);
  const open=[1,2].map((number,i)=>({number,state:'open',draft:false,
    created_at:'2026-12-02T00:00:00Z',updated_at:'2026-12-02T00:00:00Z',
    head:{sha:i?b:a},base:{ref:'main'},html_url:'https://example.invalid/pull/'+number}));
  const data=await collectPortfolio(['acme/app'],async path=>{
    if(path.includes('/compare/'))return {status:'ahead',ahead_by:1,behind_by:0,merge_base_commit:{sha:a}};
    if(path.endsWith('/pulls/1'))return open[0];
    if(path.endsWith('/pulls/2'))return open[1];
    if(path.includes('state=closed'))return [row];
    return open;
  },{now,days:3,inspect:0,delivery:true,successorNominations:{'acme/app':[
    {predecessor:1,successor:2,predecessorHead:a,successorHead:b}]}});
  assert.equal(data.reports[0].delivery.merged,1);
  assert.equal(data.reports[0].successorAdvisory[0].action,'defer-discretionary');
  assert.equal(data.reports[0].successorAdvisory[0].requiredChecks,'unchanged');
  assert.equal(data.reports[0].priority.length,2);
  assert.ok(data.reports[0].priority.every(p=>p.ci==='not-inspected'));
});
