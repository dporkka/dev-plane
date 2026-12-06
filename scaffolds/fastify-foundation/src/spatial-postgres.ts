import {randomUUID} from 'node:crypto';
import type {Pool} from 'pg';
import {withTenant} from './postgres.js';
import {parseViewport,type Viewport} from './geo.js';
import {validatePoint,maxPoints,type PointInput} from './geojson.js';

export type StoredPoint=Readonly<PointInput & {id:string;revision:number}>;
type Row={id:string;revision:number;label:string;longitude:number;latitude:number};
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const columns='id,revision,label,ST_X(point) AS longitude,ST_Y(point) AS latitude';
function result(row:Row):StoredPoint{
 if(!uuid.test(row.id)||!Number.isSafeInteger(row.revision)||row.revision<1||row.revision>2147483646)throw new Error('invalid stored point');
 return {id:row.id,revision:row.revision,...validatePoint({label:row.label,longitude:row.longitude,latitude:row.latitude})};
}
/** Trusted application adapter. Authenticate and authorize spatial operations
 * before calling it. It is not a public import or editing endpoint. */
export class PostgisPointStore{
 constructor(private readonly pool:Pool){}
 async importPoints(tenantId:string,values:readonly PointInput[]):Promise<readonly StoredPoint[]>{
  if(!Array.isArray(values)||values.length>maxPoints)throw new Error('oversized point import');
  const points=values.map(validatePoint);
  return withTenant(this.pool,tenantId,async client=>{
   const rows:StoredPoint[]=[];
   for(const p of points){
    const r=await client.query<Row>('INSERT INTO foundation_points(tenant_id,id,label,point) VALUES($1,$2,$3,ST_SetSRID(ST_MakePoint($4,$5),4326)) RETURNING '+columns,[tenantId,randomUUID(),p.label,p.longitude,p.latitude]);
    if(!r.rows[0])throw new Error('missing inserted point');
    rows.push(result(r.rows[0]));
   }
   return rows;
  });
 }
 async viewport(tenantId:string,viewport:Viewport):Promise<readonly StoredPoint[]>{
  const boxes=parseViewport(viewport);
  return withTenant(this.pool,tenantId,async client=>{
   const args:(string|number)[]=[tenantId];
   const conditions=boxes.map(b=>{
    const i=args.length+1;args.push(b.west,b.south,b.east,b.north);
    return 'ST_Intersects(point,ST_MakeEnvelope($'+i+',$'+(i+1)+',$'+(i+2)+',$'+(i+3)+',4326))';
   });
   const r=await client.query<Row>('SELECT '+columns+' FROM foundation_points WHERE tenant_id=$1 AND ('+conditions.join(' OR ')+') ORDER BY id LIMIT 501',args);
   if(r.rows.length>maxPoints)throw new Error('viewport exceeds point limit; narrow the viewport');
   return r.rows.map(result);
  });
 }
 async replace(tenantId:string,id:string,revision:number,input:PointInput):Promise<StoredPoint|null>{
  if(!uuid.test(id)||!Number.isSafeInteger(revision)||revision<1||revision>2147483646)throw new Error('invalid point identity or revision');
  const p=validatePoint(input);
  return withTenant(this.pool,tenantId,async client=>{
   const r=await client.query<Row>('UPDATE foundation_points SET label=$4,point=ST_SetSRID(ST_MakePoint($5,$6),4326),revision=revision+1 WHERE tenant_id=$1 AND id=$2 AND revision=$3 AND revision<2147483646 RETURNING '+columns,[tenantId,id,revision,p.label,p.longitude,p.latitude]);
   return r.rows[0]?result(r.rows[0]):null;
  });
 }
}
