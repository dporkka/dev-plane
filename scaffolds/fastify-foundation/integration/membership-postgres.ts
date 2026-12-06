import assert from 'node:assert/strict';
import {Pool} from 'pg';
import {buildApp} from '../src/app.js';
import {defineResource} from '../src/resource.js';
import {membershipAuthenticator} from '../src/identity.js';
import {PostgresMembershipStore} from '../src/membership-postgres.js';
import {selectIdentityVerifier} from '../src/identity-providers.js';

const host=process.env.FOUNDATION_TEST_SOCKET, owner=process.env.FOUNDATION_TEST_OWNER;
if(!host?.startsWith('/tmp/foundation-pg.')||!owner)throw new Error('disposable fixture required');
const pool=new Pool({host,port:5432,database:'foundation_test',user:'foundation_runtime',max:1});
const admin=new Pool({host,port:5432,database:'foundation_test',user:owner,max:1});
const a='aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',b='bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const resource=defineResource({id:'assets',permission:'assets:read',fields:[{id:'name',kind:'text',filterable:true,sortable:true}]});
const store=new PostgresMembershipStore(pool);
const verify=selectIdentityVerifier('nuauth',{
 nuauth:{issuer:'fixture-a',verify:async req=>{
  const token=req.headers.authorization;
  if(token==='wrong-issuer')return {issuer:'fixture-b',subject:'alice',tenantId:a};
  if(token==='alice'||token==='bob'||token==='no-member')return {issuer:'fixture-a',subject:token,tenantId:a};
  if(token==='other-tenant')return {issuer:'fixture-a',subject:'alice',tenantId:b};
  return null;
 }},
});
const app=buildApp({resources:[resource],authenticate:membershipAuthenticator(verify,identity=>store.lookup(identity))});
const request=(token:string)=>app.inject({url:'/api/v1/resources',headers:{authorization:token,'x-tenant-id':b}});
try{
 assert.deepEqual(await store.lookup({issuer:'fixture-a',subject:'alice',tenantId:a}),{issuer:'fixture-a',subject:'alice',tenantId:a,active:true,permissions:['assets:read','assets:write']});
 assert.deepEqual(await store.lookup({issuer:'fixture-a',subject:'alice',tenantId:b}),null);
 assert.deepEqual(await store.lookup({issuer:'fixture-b',subject:'alice',tenantId:a}),null);
 assert.equal((await request('alice')).json().resources.length,1);
 assert.equal((await request('bob')).json().resources.length,0);
 for(const token of ['wrong-issuer','no-member','other-tenant'])assert.equal((await request(token)).statusCode,401);
 assert.equal((await pool.query('SELECT * FROM foundation_memberships')).rowCount,0);
 await assert.rejects(pool.query('UPDATE foundation_memberships SET active=true'),/permission denied/);
 await admin.query('UPDATE foundation_memberships SET active=false WHERE tenant_id=$1 AND issuer=$2 AND subject=$3',[a,'fixture-a','alice']);
 assert.equal((await request('alice')).statusCode,401);
 console.log('PostgreSQL membership: exact issuer/subject/tenant, role permissions, read-only runtime, inactive membership, immediate next-request revocation passed');
}finally{await app.close();await pool.end();await admin.end();}
