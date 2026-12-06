import assert from 'node:assert/strict';
import {Pool} from 'pg';
import {PostgisPointStore} from '../src/spatial-postgres.js';
import {parsePointCollection} from '../src/geojson.js';

const port=Number(process.env.FOUNDATION_SPATIAL_PORT);
if(!Number.isInteger(port)||port<1024||port>65535||!process.env.FOUNDATION_SPATIAL_PASSWORD)throw new Error('disposable loopback fixture required');
const pool=new Pool({host:'127.0.0.1',port,database:'foundation_spatial',user:'foundation_runtime',password:process.env.FOUNDATION_SPATIAL_PASSWORD,max:1});
const a='aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',b='bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const store=new PostgisPointStore(pool);
try{
 const role=await pool.query('SELECT rolsuper,rolbypassrls FROM pg_roles WHERE rolname=current_user');
 assert.deepEqual(role.rows,[{rolsuper:false,rolbypassrls:false}]);
 const v=await pool.query('SELECT postgis_full_version() AS version');console.log(v.rows[0].version);
 const p=await store.importPoints(a,parsePointCollection({type:'FeatureCollection',features:[
  {type:'Feature',geometry:{type:'Point',coordinates:[179,12]},properties:{label:'east'}},
  {type:'Feature',geometry:{type:'Point',coordinates:[-179,12]},properties:{label:'west'}},
  {type:'Feature',geometry:{type:'Point',coordinates:[0,0]},properties:{label:'center'}},
 ]}));
 await store.importPoints(b,[{longitude:179,latitude:12,label:'private'}]);
 assert.deepEqual((await store.viewport(a,{west:170,south:0,east:-170,north:20})).map(x=>x.label).sort(),['east','west']);
 assert.deepEqual((await store.viewport(b,{west:170,south:0,east:-170,north:20})).map(x=>x.label),['private']);
 assert.equal((await store.viewport(a,{west:-5,south:-5,east:5,north:5})).length,1);
 const first=p[0]!;
 assert.equal(await store.replace(b,first.id,first.revision,{longitude:0,latitude:0,label:'stolen'}),null);
 const updated=await store.replace(a,first.id,first.revision,{longitude:1,latitude:1,label:'moved'});
 assert.equal(updated?.revision,2);
 assert.equal(await store.replace(a,first.id,first.revision,{longitude:2,latitude:2,label:'stale'}),null);
 assert.equal((await pool.query('SELECT id FROM foundation_points')).rowCount,0);
 console.log('PostGIS point imports, antimeridian viewport, tenant isolation and revision editing passed');
}finally{await pool.end();}
