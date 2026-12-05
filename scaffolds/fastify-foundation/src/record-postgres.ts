import {randomUUID} from 'node:crypto';
import type {Pool} from 'pg';
import {withTenant} from './postgres.js';
import {compileGridQuery,defineResource,type Resource} from './resource.js';
import {validateValues,type GridQuery,type RecordStore,type StoredRecord,type Values} from './crud.js';

type Row={id:string;revision:number;data:unknown};
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
function record(resource:Resource,row:Row):StoredRecord{
 if(typeof row.id!=='string'||!uuid.test(row.id)||!Number.isSafeInteger(row.revision)||row.revision<1||row.revision>2147483646)throw new Error('invalid persisted record');
 return {id:row.id,revision:row.revision,values:validateValues(resource,row.data)};
}
function validID(id:string):void{if(typeof id!=='string'||!uuid.test(id))throw new Error('invalid record id');}
function validRevision(revision:number):void{if(!Number.isSafeInteger(revision)||revision<1||revision>2147483646)throw new Error('invalid revision');}

/** Generic bounded record storage. RLS is defense in depth, not a substitute
 * for the trusted membership and resource authorization boundary. Every query
 * uses explicit tenant/resource predicates and bound values; no SQL identifier
 * is constructed from resource definitions or request parameters. */
export class PostgresRecordStore implements RecordStore {
 constructor(private readonly pool:Pool){}
 async list(tenantId:string,input:Resource,query:GridQuery):Promise<readonly StoredRecord[]>{
  const resource=defineResource(input),q=compileGridQuery(resource,query);
  return withTenant(this.pool,tenantId,async client=>{
   const result=await client.query<Row>(
    'SELECT id, revision, data FROM foundation_records WHERE tenant_id=$1 AND resource_id=$2 '+
    'AND ($3::text IS NULL OR data->>$3::text = $4::text) '+
    'ORDER BY (data->$5::text) ASC NULLS LAST, id ASC LIMIT $6 OFFSET $7',
    [tenantId,resource.id,q.filter?.field??null,q.filter?.value??null,q.sort??null,q.limit,q.offset]);
   return result.rows.map(row=>record(resource,row));
  });
 }
 async get(tenantId:string,input:Resource,id:string):Promise<StoredRecord|null>{
  validID(id);const resource=defineResource(input);
  return withTenant(this.pool,tenantId,async client=>{
   const result=await client.query<Row>('SELECT id,revision,data FROM foundation_records WHERE tenant_id=$1 AND resource_id=$2 AND id=$3',[tenantId,resource.id,id]);
   return result.rows[0]?record(resource,result.rows[0]):null;
  });
 }
 async create(tenantId:string,input:Resource,values:Values):Promise<StoredRecord>{
  const resource=defineResource(input),data=validateValues(resource,values);
  return withTenant(this.pool,tenantId,async client=>{
   const result=await client.query<Row>('INSERT INTO foundation_records(tenant_id,resource_id,id,data) VALUES($1,$2,$3,$4::jsonb) RETURNING id,revision,data',[tenantId,resource.id,randomUUID(),JSON.stringify(data)]);
   if(!result.rows[0])throw new Error('missing inserted record');
   return record(resource,result.rows[0]);
  });
 }
 async replace(tenantId:string,input:Resource,id:string,revision:number,values:Values):Promise<StoredRecord|null>{
  validID(id);validRevision(revision);const resource=defineResource(input),data=validateValues(resource,values);
  return withTenant(this.pool,tenantId,async client=>{
   const result=await client.query<Row>('UPDATE foundation_records SET data=$5::jsonb, revision=revision+1 WHERE tenant_id=$1 AND resource_id=$2 AND id=$3 AND revision=$4 AND revision<2147483646 RETURNING id,revision,data',[tenantId,resource.id,id,revision,JSON.stringify(data)]);
   return result.rows[0]?record(resource,result.rows[0]):null;
  });
 }
 async remove(tenantId:string,input:Resource,id:string,revision:number):Promise<boolean>{
  validID(id);validRevision(revision);const resource=defineResource(input);
  return withTenant(this.pool,tenantId,async client=>{
   const result=await client.query('DELETE FROM foundation_records WHERE tenant_id=$1 AND resource_id=$2 AND id=$3 AND revision=$4',[tenantId,resource.id,id,revision]);
   return result.rowCount===1;
  });
 }
}
