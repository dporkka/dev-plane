#!/usr/bin/env node
// Read-only GitHub merge-event report. Neither merge nor deployment authority.
import { execFileSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';

const PAGE_SIZE = 100;
const HOUR = 3600000;
function timestamp(value) {
  if (typeof value !== 'string' || !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,3})?Z$/.test(value)) throw new Error('Invalid UTC timestamp');
  const ms = Date.parse(value);
  if (!Number.isFinite(ms) || new Date(ms).toISOString().slice(0,19) !== value.slice(0,19)) throw new Error('Invalid UTC timestamp');
  return ms;
}

export function parseWindow(since, until) {
  const start = timestamp(since), end = timestamp(until);
  if (start >= end) throw new Error('Invalid reporting window: since must precede until');
  return { since, until };
}

function nearestRank(sorted, percentile) {
  return sorted.length ? sorted[Math.ceil(sorted.length * percentile) - 1] / HOUR : null;
}

export async function collectDelivery(repo, getJson, {since, until, maxPages = 20}) {
  if (typeof repo !== 'string' || !/^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?\/(?!\.{1,2}$)[A-Za-z0-9_.-]{1,100}$/.test(repo)) throw new Error('Invalid repository');
  parseWindow(since, until);
  if (!Number.isSafeInteger(maxPages) || maxPages < 1 || maxPages > 1000) throw new Error('Invalid maxPages');
  const start = timestamp(since), end = timestamp(until);
  const seen = new Set(), lead = [];
  let previous = Infinity;
  for (let page=1; page<=maxPages; page++) {
    const rows = await getJson(`/repos/${repo}/pulls?state=closed&sort=updated&direction=desc&per_page=${PAGE_SIZE}&page=${page}`);
    if (!Array.isArray(rows) || rows.length > PAGE_SIZE) throw new Error('Invalid closed PR page');
    for (const row of rows) {
      if (!row || !Number.isSafeInteger(row.number) || row.number < 1 || row.state !== 'closed' || !Object.hasOwn(row,'merged_at')) throw new Error('Invalid closed PR record');
      if (seen.has(row.number)) throw new Error('duplicate PR: inventory may have shifted');
      seen.add(row.number);
      const created = timestamp(row.created_at), updated = timestamp(row.updated_at);
      const merged = row.merged_at === null ? null : timestamp(row.merged_at);
      if (created > updated || (merged !== null && (merged < created || merged > updated))) throw new Error('Invalid PR chronology');
      if (updated > previous) throw new Error('Invalid descending update order');
      previous = updated;
      if (merged !== null && merged >= start && merged < end) lead.push(merged-created);
    }
    // Older updated_at implies older merged_at under the validated chronology.
    if (rows.length < PAGE_SIZE || previous < start) {
      lead.sort((a,b)=>a-b);
      return {repo,since,until,merged:lead.length,
        leadTimeHours:{p50:nearestRank(lead,0.5),p90:nearestRank(lead,0.9)},
        observedClosed:seen.size,pages:page,
        caveat:'Read-only, non-atomic GitHub observation; merge events are not deployments, customer outcomes or unique feature deliveries. Lead time is creation-to-merge, nearest rank.'};
    }
  }
  throw new Error('Closed PR inventory incomplete: increase maxPages');
}

async function main(args) {
  if (args.length !== 3 && args.length !== 4) throw new Error('Usage: node scripts/pr-delivery-report.mjs OWNER/REPO SINCE_UTC UNTIL_UTC [MAX_PAGES]');
  const [repo,since,until,limit] = args;
  const report = await collectDelivery(repo, async path => JSON.parse(execFileSync('gh',['api',path],{encoding:'utf8',timeout:30000,maxBuffer:16*1024*1024})),{...parseWindow(since,until),maxPages:limit === undefined ? 20 : Number(limit)});
  process.stdout.write(JSON.stringify(report,null,2)+'\n');
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main(process.argv.slice(2)).catch(error=>{console.error(error.message);process.exitCode=1;});
}
