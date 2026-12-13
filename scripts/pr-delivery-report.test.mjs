import assert from 'node:assert/strict';
import test from 'node:test';
import { collectDelivery, parseWindow } from './pr-delivery-report.mjs';

const since = '2026-12-01T00:00:00.000Z';
const until = '2026-12-04T00:00:00.000Z';
const window = parseWindow(since, until);
const pr = (number, created_at, merged_at, updated_at) => ({number, state:'closed', created_at, merged_at, updated_at});
const old = '2026-11-01T00:00:00.000Z';
const merged = '2026-12-02T00:00:00.000Z';

test('counts merges by event time rather than creation cohort, excluding abandoned and boundary merges', async () => {
  const rows = [
    pr(1, old, until, until),
    pr(2, old, null, '2026-12-03T00:00:00.000Z'),
    pr(3, old, merged, merged),
    pr(4, since, since, since),
  ];
  const report = await collectDelivery('acme/app', async () => rows, window);
  assert.equal(report.merged, 2);
  assert.equal(report.leadTimeHours.p50, 0);
  assert.equal(report.leadTimeHours.p90, 744);
});

test('paginates until a verified older update frontier', async () => {
  const first = Array.from({length:100}, (_,i) => pr(i+1, old, null, merged));
  const calls = [];
  const report = await collectDelivery('acme/app', async path => {
    calls.push(path);
    return calls.length === 1 ? first : [pr(101, old, since, since), pr(102, old, old, old)];
  }, window);
  assert.equal(report.merged, 1);
  assert.equal(calls.length, 2);
  assert.match(calls[1], /sort=updated&direction=desc.*page=2$/);
});

test('fails closed on cap, duplicate, invalid chronology and descending-order violation', async () => {
  const full = Array.from({length:100}, (_,i) => pr(i+1, old, null, merged));
  await assert.rejects(collectDelivery('acme/app', async()=>full, {...window,maxPages:1}), /incomplete/);
  await assert.rejects(collectDelivery('acme/app', async()=>[full[0],full[0]],window), /duplicate/);
  await assert.rejects(collectDelivery('acme/app', async()=>[pr(1,old,merged,old)],window), /chronology/);
  await assert.rejects(collectDelivery('acme/app', async()=>[pr(101,old,old,old),full[0]],window), /order/);
});

test('empty cohort is not a zero-hour lead time and invalid windows/repositories fail', async () => {
  const report = await collectDelivery('acme/app', async()=>[], window);
  assert.equal(report.merged,0);
  assert.deepEqual(report.leadTimeHours,{p50:null,p90:null});
  assert.throws(()=>parseWindow(until,since),/window/);
  await assert.rejects(collectDelivery('../bad',async()=>[],window),/repository/i);
});
