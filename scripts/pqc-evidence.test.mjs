import test from 'node:test';
import assert from 'node:assert/strict';
import { evaluateTransport, inventoryTree } from './pqc-evidence.mjs';

const evidence = { protocol: 'TLSv1.3', group: 'X25519MLKEM768', certificateVerified: true };
test('hybrid policy accepts verified TLS 1.3 ML-KEM exchange', () => {
  assert.equal(evaluateTransport(evidence, 'hybrid-required').decision, 'pass');
});
test('compatible mode reports classical fallback without calling it hybrid', () => {
  const result = evaluateTransport({...evidence, group:'X25519'}, 'compatible');
  assert.equal(result.decision, 'pass');
  assert.equal(result.keyExchange, 'classical');
});
test('strict hybrid mode rejects classical fallback', () => {
  assert.equal(evaluateTransport({...evidence, group:'X25519'}, 'hybrid-required').decision, 'fail');
});
test('missing, unverified and unknown negotiation never passes', () => {
  for (const input of [null, {}, {...evidence, certificateVerified:false}, {...evidence, group:'invented'}, {...evidence, protocol:'TLSv1.2'}]) {
    assert.notEqual(evaluateTransport(input, 'compatible').decision, 'pass');
  }
});
test('hybrid key exchange does not prove post-quantum authentication', () => {
  assert.notEqual(evaluateTransport(evidence, 'pq-authenticated').decision, 'pass');
  assert.notEqual(evaluateTransport({...evidence, authentication:'ML-DSA-65'}, 'pq-authenticated').decision, 'pass');
});
test('unknown profiles fail closed', () => {
  assert.throws(() => evaluateTransport(evidence, 'strict-ish'), /profile/);
});
test('inventory records pinned candidate paths, not algorithm assertions', () => {
  const result=inventoryTree({sha:'a'.repeat(40),truncated:false,tree:[
    {type:'blob',path:'src/crypto/keyring.go',sha:'b'.repeat(40)},
    {type:'blob',path:'Cargo.lock',sha:'c'.repeat(40)},
    {type:'blob',path:'src/index.ts',sha:'d'.repeat(40)},
    {type:'tree',path:'src/crypto',sha:'e'.repeat(40)}
  ]});
  assert.equal(result.status,'candidate-only');
  assert.deepEqual(result.candidates.map(x=>x.path),['Cargo.lock','src/crypto/keyring.go']);
  assert.equal(result.treeSha,'a'.repeat(40));
});
test('truncated or unpinned tree is rejected', () => {
  for (const input of [{sha:'a'.repeat(40),truncated:true,tree:[]},{tree:[]},{sha:'a'.repeat(40),truncated:false,tree:[{type:'blob',path:'crypto.go'}]}]) assert.throws(()=>inventoryTree(input));
});
test('empty candidate list is not proof of absence', () => {
  assert.equal(inventoryTree({sha:'a'.repeat(40),truncated:false,tree:[]}).status,'candidate-only');
});
