import assert from 'node:assert/strict';
import {test} from 'node:test';
import {buildApp} from '../src/app.js';
import {defineResource} from '../src/resource.js';
import {resourceDocument, validateValues, type RecordStore, type StoredRecord} from '../src/crud.js';
import {membershipAuthenticator} from '../src/identity.js';

const tenant='aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const other='bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const recordID='cccccccc-cccc-4ccc-8ccc-cccccccccccc';
const resource=defineResource({id:'assets',permission:'assets:read',fields:[
 {id:'name',kind:'text',filterable:true,sortable:true},
 {id:'count',kind:'number',filterable:false,sortable:true},
 {id:'active',kind:'boolean',filterable:false,sortable:false},
 {id:'acquired',kind:'date',filterable:false,sortable:true},
]});
const values={name:'chair',count:2,active:true,acquired:'2026-12-05'};
const record:StoredRecord={id:recordID,revision:1,values};
test('resource contracts generate strict validation and matching OpenAPI operations',()=>{
 assert.deepEqual(validateValues(resource,values),values);
 for(const invalid of [{...values,tenantId:other},{...values,count:'2'},{...values,acquired:'2026-02-30'},{...values,name:'x'.repeat(257)},{name:'x'}]) assert.throws(()=>validateValues(resource,invalid));
 const doc=resourceDocument([{resource,writePermission:'assets:write'}]);
 assert.equal(doc.openapi,'3.1.0');
 assert.ok(doc.paths['/api/v1/resources/assets/records']?.post);
 assert.ok(doc.paths['/api/v1/resources/assets/records/{id}']?.delete);
});
test('membership adapter binds issuer, subject, selected tenant and active permissions',async()=>{
 const verifier=async()=>({issuer:'trusted',subject:'user',tenantId:tenant});
 const adapter=membershipAuthenticator(verifier,async identity=>({...identity,active:true,permissions:['assets:read']}));
 const app=buildApp({resources:[resource],authenticate:adapter});
 try {assert.equal((await app.inject('/api/v1/resources')).statusCode,200);} finally {await app.close();}
 const wrong=membershipAuthenticator(verifier,async identity=>({...identity,tenantId:other,active:true,permissions:['assets:read']}));
 const denied=buildApp({resources:[resource],authenticate:wrong});
 try {assert.equal((await denied.inject('/api/v1/resources')).statusCode,401);} finally {await denied.close();}
});
test('generated CRUD denies unauthenticated or unauthorized calls and validates before store access',async()=>{
 let calls=0;
 const store:RecordStore={
  async list(t,r,q){calls++;assert.equal(t,tenant);assert.equal(r.id,'assets');assert.equal(q.limit,5);return [record];},
  async get(){calls++;return record;},
  async create(t,r,v){calls++;assert.equal(t,tenant);assert.deepEqual(v,values);return record;},
  async replace(){calls++;return null;},
  async remove(){calls++;return false;},
 };
 const app=buildApp({crud:[{resource,writePermission:'assets:write',store}],authenticate:async req=>{
  if(req.headers.authorization==='reader')return {tenantId:tenant,permissions:['assets:read']};
  if(req.headers.authorization==='writer')return {tenantId:tenant,permissions:['assets:read','assets:write']};
  return null;
 }});
 const url='/api/v1/resources/assets/records';
 try{
  assert.equal((await app.inject(url)).statusCode,401);
  assert.equal((await app.inject({method:'POST',url,headers:{authorization:'reader'},payload:values})).statusCode,403);
  assert.equal((await app.inject({method:'POST',url,headers:{authorization:'writer'},payload:{...values,tenantId:other}})).statusCode,400);
  assert.equal((await app.inject({url:url+'?sort=unknown',headers:{authorization:'reader'}})).statusCode,400);
  assert.equal((await app.inject({url:url+'?limit=5&limit=6',headers:{authorization:'reader'}})).statusCode,400);
  assert.equal(calls,0);
  const list=await app.inject({url:url+'?limit=5',headers:{authorization:'reader','x-tenant-id':other}});
  assert.equal(list.statusCode,200);assert.deepEqual(list.json(),{records:[record]});
  assert.equal((await app.inject({method:'POST',url,headers:{authorization:'writer'},payload:values})).statusCode,201);
  assert.equal((await app.inject({method:'PUT',url:url+'/'+recordID,headers:{authorization:'writer'},payload:{revision:1,values}})).statusCode,409);
  assert.equal((await app.inject({method:'DELETE',url:url+'/'+recordID+'?revision=1',headers:{authorization:'writer'}})).statusCode,409);
  assert.equal(calls,4);
 }finally{await app.close();}
});

test('resource text rejects PostgreSQL-incompatible Unicode before persistence',()=>{
 assert.throws(()=>validateValues(resource,{...values,name:String.fromCharCode(0)}));
 assert.throws(()=>validateValues(resource,{...values,name:String.fromCharCode(0xd800)}));
 assert.equal(validateValues(resource,{...values,name:'asset 😀'}).name,'asset 😀');
});
test('filter values reject invalid Unicode before a store invocation',async()=>{
 const store:RecordStore={
  async list(){throw new Error('invalid request reached store');},
  async get(){return null;},async create(){return record;},async replace(){return null;},async remove(){return false;},
 };
 const app=buildApp({crud:[{resource,writePermission:'assets:write',store}],authenticate:async()=>({tenantId:tenant,permissions:['assets:read']})});
 try{
  const res=await app.inject('/api/v1/resources/assets/records?filterField=name&filterValue=%00');
  assert.equal(res.statusCode,400);
 }finally{await app.close();}
});
