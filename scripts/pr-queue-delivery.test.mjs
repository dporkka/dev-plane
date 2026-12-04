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
