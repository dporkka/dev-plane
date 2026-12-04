import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { test } from 'node:test';

const dockerfile = readFileSync(new URL('../../infra/docker/worker.Dockerfile', import.meta.url), 'utf8');
const workspace = readFileSync(new URL('../../go.work', import.meta.url), 'utf8');
const builder = dockerfile.split(/^FROM /m)[1];
const copies = [...builder.matchAll(/^COPY\s+([^\n]+)$/gm)].map(m => m[1].trim().split(/\s+/));
const tracked = new Set(execFileSync('git', ['ls-files'], {encoding:'utf8'}).trim().split('\n'));

test('worker builder uses the workspace toolchain without automatic downloads', () => {
  const toolchain = workspace.match(/^toolchain go(\S+)$/m)?.[1];
  assert.ok(toolchain);
  assert.match(builder, new RegExp('^docker[.]io/library/golang:' + toolchain.replaceAll('.', '\\.') + '-alpine AS builder'));
  assert.match(builder, /^ENV GOTOOLCHAIN=local$/m);
  assert.match(dockerfile, /^FROM docker[.]io\/library\/alpine:latest$/m);
});

test('worker builder copies all workspace modules with source before compiling', () => {
  const modules = [...workspace.matchAll(/^\s+\.\/([^\s]+)$/gm)].map(m => m[1]);
  assert.ok(modules.length > 20);
  assert.ok(copies.some(c => c[0] === 'go.work' && c[1] === './'));
  for (const module of modules) {
    assert.ok(tracked.has(module + '/go.mod'), module + ' is tracked');
    assert.ok(copies.some(c => c.length === 2 && c[0].endsWith('/') && c[1] === './' + c[0] && (module + '/').startsWith(c[0])), 'missing workspace source: ' + module);
  }
  assert.doesNotMatch(builder, /go work sync|COPY[^\n]*go\.work\.sum|COPY\s+bin\//);
  assert.match(builder, /CGO_ENABLED=1 GOOS=linux go build[^\n]*\.\/apps\/worker\/cmd\/worker\s*$/m);
  assert.match(dockerfile, /^COPY --from=builder \/out\/worker \.\/worker$/m);
});
