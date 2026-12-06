import assert from 'node:assert/strict';
import {Pool} from 'pg';
import {buildApp} from '../src/app.js';
import {defineResource} from '../src/resource.js';
import {PostgresRecordStore} from '../src/record-postgres.js';
import {membershipAuthenticator} from '../src/identity.js';

const host=process.env.FOUNDATION_TEST_SOCKET;
if(!host||!host.startsWith('/'))throw new Error('disposable Unix socket required');
const pool=new Pool({host,port:5432,database:'foundation_test',user:'foundation_runtime',max:2});
const a='aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',b='bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const store=new PostgresRecordStore(pool);
const assets=defineResource({id:'assets',permission:'assets:read',fields:[{id:'name',kind:'text',filterable:true,sortable:true},{id:'quantity',kind:'number',filterable:false,sortable:true}]});
const locations=defineResource({id:'locations',permission:'locations:read',fields:[{id:'label',kind:'text',filterable:true,sortable:true},{id:'latitude',kind:'number',filterable:false,sortable:true}]});
const metrics=defineResource({id:'metrics',permission:'metrics:read',fields:[{id:'label',kind:'text',filterable:true,sortable:true},{id:'value',kind:'number',filterable:false,sortable:true}]});
const definitions=[assets,locations,metrics];
const app=buildApp({crud:definitions.map(resource=>({resource,writePermission:resource.id+':write',store})),
 authenticate:membershipAuthenticator(async req=>{
  const token=req.headers.authorization;
  return token==='a'||token==='b'||token==='reader'?{issuer:'fixture',subject:token,tenantId:token==='b'?b:a}:null;
 },async identity=>({...identity,active:true,permissions:definitions.flatMap(r=>identity.subject==='reader'?[r.permission]:[r.permission,r.id+':write'])}))
});
const path='/api/v1/resources/assets/records';
const inject=(method:'GET'|'POST'|'PUT'|'DELETE',url:string,authorization:string,payload?:object)=>app.inject({method,url,headers:{authorization},...(payload?{payload}:{})});
try{
 const role=await pool.query("select rolsuper,rolbypassrls from pg_roles where rolname=current_user");
 assert.deepEqual(role.rows,[{rolsuper:false,rolbypassrls:false}]);
 const r1=await inject('POST',path,'a',{name:'chair',quantity:10});assert.equal(r1.statusCode,201,r1.body);
 const id=r1.json().id as string;
 const r2=await inject('POST',path,'a',{name:'desk',quantity:2});assert.equal(r2.statusCode,201,r2.body);
 assert.equal((await inject('POST',path,'b',{name:'private',quantity:1})).statusCode,201);
 assert.deepEqual((await inject('GET',path+'?sort=quantity','a')).json().records.map((r:{values:{name:string}})=>r.values.name),['desk','chair']);
 assert.deepEqual((await inject('GET',path+'?filterField=name&filterValue=chair','a')).json().records.map((r:{id:string})=>r.id),[id]);
 assert.equal((await inject('GET',path+'/'+id,'b')).statusCode,404);
 assert.equal((await inject('PUT',path+'/'+id,'b',{revision:1,values:{name:'stolen',quantity:1}})).statusCode,409);
 assert.equal((await inject('DELETE',path+'/'+id+'?revision=1','b')).statusCode,409);
 assert.equal((await inject('POST',path,'reader',{name:'denied',quantity:1})).statusCode,403);
 const competing=await Promise.all([inject('PUT',path+'/'+id,'a',{revision:1,values:{name:'updated',quantity:3}}),inject('PUT',path+'/'+id,'a',{revision:1,values:{name:'updated2',quantity:4}})]);
 assert.deepEqual(competing.map(r=>r.statusCode).sort(),[200,409]);
 assert.equal((await inject('GET',path+'/'+id,'a')).json().revision,2);
 assert.equal((await inject('DELETE',path+'/'+id+'?revision=1','a')).statusCode,409);
 assert.equal((await inject('DELETE',path+'/'+id+'?revision=2','a')).statusCode,204);
 assert.equal((await inject('GET',path+'/'+id,'a')).statusCode,404);
 for(const [resource,values] of [[locations,{label:'library',latitude:12}],[metrics,{label:'utilization',value:0.25}]] as const){
  const url='/api/v1/resources/'+resource.id+'/records';
  assert.equal((await inject('POST',url,'a',values)).statusCode,201);
  assert.equal((await inject('GET',url,'a')).json().records.length,1);
  assert.equal((await inject('GET',url,'b')).json().records.length,0);
 }
 assert.equal((await pool.query('select id from foundation_records')).rowCount,0);
 console.log('PostgreSQL resource API: three unrelated resource schemas, RLS, typed sorting, filtering, optimistic concurrency and tenant denial passed');
}finally{await app.close();await pool.end();}
