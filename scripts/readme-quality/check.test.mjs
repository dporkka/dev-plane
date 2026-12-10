import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkReadme } from './check.mjs';
const paths = new Set(['docs/setup.md', 'LICENSE']);
const run = (body) => checkReadme(body, 'Example', paths);
test('accepts expected heading and existing paths', () => {
  assert.deepEqual(run('# Example\n[Setup](docs/setup.md)\n[License](LICENSE)'), []);
});
test('rejects stale product heading', () => {
  assert.deepEqual(run('# Old'), ['Expected first H1: Example']);
});
test('reports duplicate H1', () => {
  assert.deepEqual(run('# Example\n# Legacy'), ['Expected exactly one H1']);
});
test('reports missing local paths without checking external URLs', () => {
  assert.deepEqual(run('# Example\n[missing](docs/no.md#x) [external](https://example.org) [anchor](#x)'), ['Missing tracked path: docs/no.md']);
});
test('ignores fenced examples and comments', () => {
  assert.deepEqual(run('# Example\n```sh\n# shell comment\n[x](missing)\n```\n<!--\n# hidden\n[x](missing)\n-->'), []);
});
test('rejects escaping the repository', () => {
  assert.deepEqual(run('# Example\n[x](../outside.md)'), ['Path escapes repository: ../outside.md']);
});
