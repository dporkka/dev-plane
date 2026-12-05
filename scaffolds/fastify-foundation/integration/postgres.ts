import assert from 'node:assert/strict';
import {Pool} from 'pg';
import {withTenant} from '../src/postgres.js';

const host=process.env.FOUNDATION_TEST_SOCKET;
if(!host || !host.startsWith('/')) throw new Error('disposable Unix socket required');
const pool=new Pool({host,port:5432,database:'foundation_test',user:'foundation_runtime',max:1});
const a='aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', b='bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
try {
 const role=await pool.query("select rolsuper,rolbypassrls from pg_roles where rolname=current_user");
 assert.deepEqual(role.rows,[{rolsuper:false,rolbypassrls:false}]);
 const visible=async(tenantId:string)=>withTenant(pool,tenantId,async client=>(await client.query('select name from sample_records order by name')).rows);
 assert.deepEqual(await visible(a),[{name:'alpha'}]);
 assert.deepEqual(await visible(b),[{name:'beta'}]);
 assert.equal((await pool.query('select name from sample_records')).rowCount,0);
 await assert.rejects(withTenant(pool,a,client=>client.query('insert into sample_records (tenant_id,name) values ($1,$2)',[b,'wrong'])),/row-level security/);
 assert.deepEqual(await visible(b),[{name:'beta'}]);
 await assert.rejects(withTenant(pool,a,async client=>{await client.query('insert into sample_records (tenant_id,name) values ($1,$2)',[a,'rollback']); throw new Error('rollback marker');}),/rollback marker/);
 assert.deepEqual(await visible(a),[{name:'alpha'}]);
 await assert.rejects(withTenant(pool,'bad',async()=>0),/invalid tenant/);
 console.log('PostgreSQL: actual non-owner tenant reads, foreign writes, rollback and pool context reset passed');
} finally {await pool.end();}
