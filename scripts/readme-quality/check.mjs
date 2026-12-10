import { posix } from 'node:path';
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

// Advisory subset of Markdown; not a parser or a release qualification gate.
export function checkReadme(body, expectedTitle, trackedPaths) {
  const errors = [];
  const headings = [];
  let fence = null;
  for (const line of body.replace(/<!--[^]*?-->/g, '').split(/\r?\n/)) {
    const marker = line.match(/^ {0,3}(`{3,}|~{3,})/);
    if (marker) {
      if (!fence) fence = marker[1];
      else if (marker[1][0] === fence[0] && marker[1].length >= fence.length && line.trim() === marker[1]) fence = null;
      continue;
    }
    if (fence || /^( {4}|\t)/.test(line)) continue;
    const heading = line.match(/^#\s+(.+?)\s*$/);
    if (heading) headings.push(heading[1]);
    for (const match of line.matchAll(/\]\(([^\s()<>]+)\)/g)) {
      const target = match[1];
      if (/^(?:[a-z][a-z0-9+.-]*:|\/\/|#)/i.test(target)) continue;
      const path = posix.normalize(target.split(/[?#]/)[0]);
      if (path === '..' || path.startsWith('../') || path.startsWith('/')) {
        errors.push(`Path escapes repository: ${target}`);
      } else if (path !== '.' && !trackedPaths.has(path) && !trackedPaths.has(path.replace(/\/$/, '')) && ![...trackedPaths].some(p => p.startsWith(path.replace(/\/$/, '') + '/'))) {
        errors.push(`Missing tracked path: ${path}`);
      }
    }
  }
  if (headings.length !== 1) errors.unshift('Expected exactly one H1');
  if (headings[0] !== expectedTitle) errors.unshift(`Expected first H1: ${expectedTitle}`);
  return [...new Set(errors)];
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const title = process.argv[2];
  if (!title) { console.error('Usage: node check.mjs "Expected product title" (from repository root)'); process.exitCode = 2; }
  else {
    const tracked = new Set(execFileSync('git', ['ls-files', '-z'], { encoding: 'utf8', maxBuffer: 32 * 1024 * 1024 }).split('\0').filter(Boolean));
    const errors = checkReadme(readFileSync('README.md', 'utf8'), title, tracked);
    for (const error of errors) console.error(error);
    process.exitCode = errors.length ? 1 : 0;
  }
}
