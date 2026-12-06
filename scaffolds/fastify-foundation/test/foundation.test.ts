import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildApp } from '../src/app.js';
import { defineResource, compileGridQuery } from '../src/resource.js';
import { parseViewport } from '../src/geo.js';

const resource = defineResource({
  id: 'places',
  permission: 'places:read',
  fields: [
    { id: 'name', kind: 'text', filterable: true, sortable: true },
    { id: 'status', kind: 'text', filterable: true, sortable: false },
    { id: 'internal', kind: 'text', filterable: false, sortable: false },
  ],
});
test('public health and private metadata deny by default', async () => {
  const app = buildApp({resources:[resource]});
  try {
    assert.equal((await app.inject('/health')).statusCode, 200);
    assert.equal((await app.inject('/api/v1/resources')).statusCode, 401);
  } finally { await app.close(); }
});
test('trusted identity filters metadata; tenant headers cannot establish identity', async () => {
  const app = buildApp({resources:[resource], authenticate: async req => req.headers.authorization === 'test' ? {tenantId:'tenant-a', permissions:['places:read']} : null});
  try {
    assert.equal((await app.inject({url:'/api/v1/resources',headers:{'x-tenant-id':'tenant-b'}})).statusCode,401);
    const response=await app.inject({url:'/api/v1/resources',headers:{authorization:'test','x-tenant-id':'tenant-b'}});
    assert.equal(response.statusCode,200);
    assert.deepEqual(response.json(), {resources:[resource]});
  } finally { await app.close(); }
});
test('authenticated principal without permission sees no resources', async () => {
  const app=buildApp({resources:[resource],authenticate:async()=>({tenantId:'tenant-a',permissions:[]})});
  try {assert.deepEqual((await app.inject('/api/v1/resources')).json(),{resources:[]});} finally {await app.close();}
});
test('duplicate resources and unbounded or unauthorized grid queries fail closed', () => {
  assert.throws(()=>buildApp({resources:[resource,resource]}));
  assert.throws(()=>defineResource({id:'bad/path',permission:'x:read',fields:[]}));
  assert.throws(()=>compileGridQuery(resource,{limit:101}));
  assert.throws(()=>compileGridQuery(resource,{sort:'internal'}));
  assert.throws(()=>compileGridQuery(resource,{filter:{field:'internal',value:'x'}}));
  assert.throws(()=>compileGridQuery(resource,{limit:1,tenantId:'other'}));
  assert.deepEqual(compileGridQuery(resource,{limit:20,sort:'name',filter:{field:'status',value:'open'}}),{limit:20,offset:0,sort:'name',filter:{field:'status',value:'open'}});
});
test('viewport validates coordinates and splits antimeridian explicitly', () => {
  assert.deepEqual(parseViewport({west:170,south:-20,east:-170,north:20}),[{west:170,south:-20,east:180,north:20},{west:-180,south:-20,east:-170,north:20}]);
  assert.throws(()=>parseViewport({west:0,south:-91,east:1,north:20}));
  assert.throws(()=>parseViewport({west:0,south:10,east:1,north:0}));
  assert.throws(()=>parseViewport({west:0,south:0,east:0,north:0}));
  assert.throws(()=>parseViewport({west:NaN,south:0,east:1,north:1}));
});
