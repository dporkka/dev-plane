import type {FastifyInstance,FastifyReply,FastifyRequest} from 'fastify';
import type {Authenticator,Principal} from './app.js';
import {compileGridQuery,defineResource,isBoundedText,type Resource} from './resource.js';

export type Values=Readonly<Record<string,string|number|boolean>>;
export type StoredRecord=Readonly<{id:string;revision:number;values:Values}>;
export type GridQuery=ReturnType<typeof compileGridQuery>;
export interface RecordStore {
 list(tenantId:string,resource:Resource,query:GridQuery):Promise<readonly StoredRecord[]>;
 get(tenantId:string,resource:Resource,id:string):Promise<StoredRecord|null>;
 create(tenantId:string,resource:Resource,values:Values):Promise<StoredRecord>;
 replace(tenantId:string,resource:Resource,id:string,revision:number,values:Values):Promise<StoredRecord|null>;
 remove(tenantId:string,resource:Resource,id:string,revision:number):Promise<boolean>;
}
export type CrudSpec=Readonly<{resource:Resource;writePermission:string}>;
export type CrudBinding=Readonly<CrudSpec & {store:RecordStore}>;
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const permission=/^[a-z][a-z0-9_-]{0,63}:[a-z][a-z0-9_-]{0,63}$/;
class InvalidInput extends Error {}
function invalid():never {throw new InvalidInput('invalid resource input');}
function object(input:unknown):Record<string,unknown>{
 if(typeof input!=='object'||input===null||Array.isArray(input)||![Object.prototype,null].includes(Object.getPrototypeOf(input)))return invalid();
 return input as Record<string,unknown>;
}
// Fastify's query parser may use a custom empty prototype. Copy only
// own enumerable entries into a plain object before strict validation.
function parsedRequestObject(input:unknown):Record<string,unknown>{
 if(typeof input!=='object'||input===null||Array.isArray(input))return invalid();
 return Object.fromEntries(Object.entries(input));
}
function own(input:Record<string,unknown>,key:string):unknown{return Object.hasOwn(input,key)?input[key]:undefined;}
function exact(input:unknown,keys:readonly string[]):Record<string,unknown>{
 const o=object(input);
 if(Object.keys(o).length!==keys.length||keys.some(k=>!Object.hasOwn(o,k)))return invalid();
 return o;
}
function date(value:unknown):boolean{
 if(typeof value!=='string'||!/^[0-9]{4}-[0-9]{2}-[0-9]{2}$/.test(value)||value.startsWith('0000'))return false;
 const parsed=new Date(value+'T00:00:00.000Z');
 return Number.isFinite(parsed.getTime())&&parsed.toISOString().slice(0,10)===value;
}
export function validateValues(resource:Resource,input:unknown):Values{
 const o=exact(input,resource.fields.map(f=>f.id));
 const entries=resource.fields.map(field=>{
  const v=own(o,field.id);
  if(field.kind==='text'?!isBoundedText(v):
    field.kind==='number'?(typeof v!=='number'||!Number.isFinite(v)):
    field.kind==='boolean'?typeof v!=='boolean':!date(v))return invalid();
  return [field.id,v] as [string,string|number|boolean];
 });
 return Object.freeze(Object.fromEntries(entries));
}
function revision(v:unknown):number{
 if(typeof v!=='number'||!Number.isSafeInteger(v)||v<1||v>2147483646)return invalid();
 return v;
}
function numeric(v:unknown):number{
 if(typeof v!=='string'||!(/^(0|[1-9][0-9]{0,9})$/).test(v))return invalid();
 return Number(v);
}
function idOf(request:FastifyRequest):string{
 const id=own(parsedRequestObject(request.params),'id');
 if(typeof id!=='string'||!uuid.test(id))return invalid();
 return id;
}
function listQuery(resource:Resource,input:unknown):GridQuery{
 const q=parsedRequestObject(input);
 if(Object.keys(q).some(k=>!['limit','offset','sort','filterField','filterValue'].includes(k)))return invalid();
 const descriptor:Record<string,unknown>={};
 for(const key of ['limit','offset'])if(Object.hasOwn(q,key))descriptor[key]=numeric(q[key]);
 if(Object.hasOwn(q,'sort'))descriptor.sort=q.sort;
 if(Object.hasOwn(q,'filterField')||Object.hasOwn(q,'filterValue'))descriptor.filter={field:q.filterField,value:q.filterValue};
 try{return compileGridQuery(resource,descriptor);}catch{return invalid();}
}
function checked(spec:CrudSpec):CrudSpec{
 const resource=defineResource(spec.resource);
 if(!permission.test(spec.writePermission)||spec.writePermission===resource.permission)throw new Error('distinct explicit write permission required');
 return {resource,writePermission:spec.writePermission};
}
function recordOutput(resource:Resource,record:StoredRecord):StoredRecord{
 if(typeof record.id!=='string'||!uuid.test(record.id))throw new Error('invalid store result');
 try{return {id:record.id,revision:revision(record.revision),values:validateValues(resource,record.values)};}
 catch{throw new Error('invalid store result');}
}
async function principalFor(auth:Authenticator|undefined,request:FastifyRequest,reply:FastifyReply,permissions:readonly string[]):Promise<Principal|null>{
 reply.header('cache-control','private, no-store');
 const principal=await auth?.(request);
 if(!principal||typeof principal.tenantId!=='string'||!uuid.test(principal.tenantId)||!Array.isArray(principal.permissions)){
  await reply.code(401).send({error:'unauthenticated'});return null;
 }
 if(!permissions.every(p=>principal.permissions.includes(p))){
  await reply.code(403).send({error:'forbidden'});return null;
 }
 return principal;
}
export function registerResourceRoutes(app:FastifyInstance,binding:CrudBinding,auth:Authenticator|undefined):void{
 const {resource,writePermission}=checked(binding);
 const store=binding.store;
 const base='/api/v1/resources/'+resource.id+'/records';
 type Handler=(request:FastifyRequest,reply:FastifyReply,principal:Principal)=>Promise<unknown>;
 const guard=(write:boolean,handler:Handler)=>async(request:FastifyRequest,reply:FastifyReply)=>{
  const principal=await principalFor(auth,request,reply,write?[resource.permission,writePermission]:[resource.permission]);
  if(!principal)return;
  try{return await handler(request,reply,principal);}catch(error){
   if(error instanceof InvalidInput)return reply.code(400).send({error:'invalid_input'});
   throw error;
  }
 };
 app.get(base,guard(false,async(req,_reply,p)=>{
  const records=await store.list(p.tenantId,resource,listQuery(resource,req.query));
  if(records.length>100)throw new Error('store response exceeds bound');
  return {records:records.map(record=>recordOutput(resource,record))};
 }));
 app.get(base+'/:id',guard(false,async(req,reply,p)=>{
  const result=await store.get(p.tenantId,resource,idOf(req));
  return result?recordOutput(resource,result):reply.code(404).send({error:'not_found'});
 }));
 app.post(base,guard(true,async(req,reply,p)=>{
  const result=await store.create(p.tenantId,resource,validateValues(resource,req.body));
  return reply.code(201).send(recordOutput(resource,result));
 }));
 app.put(base+'/:id',guard(true,async(req,reply,p)=>{
  const id=idOf(req),body=exact(req.body,['revision','values']);
  const result=await store.replace(p.tenantId,resource,id,revision(body.revision),validateValues(resource,body.values));
  return result?recordOutput(resource,result):reply.code(409).send({error:'conflict'});
 }));
 app.delete(base+'/:id',guard(true,async(req,reply,p)=>{
  const id=idOf(req),query=exact(parsedRequestObject(req.query),['revision']);
  return await store.remove(p.tenantId,resource,id,revision(numeric(query.revision)))?reply.code(204).send():reply.code(409).send({error:'conflict'});
 }));
}
function valueSchema(resource:Resource){
 return {type:'object',additionalProperties:false,required:resource.fields.map(f=>f.id),properties:Object.fromEntries(resource.fields.map(f=>[f.id,f.kind==='text'?{type:'string',maxLength:256}:f.kind==='date'?{type:'string',format:'date'}:{type:f.kind}]))};
}
export function resourceDocument(specs:readonly CrudSpec[]){
 const paths:Record<string,Record<string,unknown>>={};
 for(const input of specs){
  const {resource,writePermission}=checked(input);
  const base='/api/v1/resources/'+resource.id+'/records';
  if(Object.hasOwn(paths,base))throw new Error('duplicate resource');
  const values=valueSchema(resource);
  const rev={type:'integer',minimum:1,maximum:2147483646};
  const rec={type:'object',additionalProperties:false,required:['id','revision','values'],properties:{id:{type:'string',format:'uuid'},revision:rev,values}};
  const content=(schema:unknown)=>({'application/json':{schema}});
  const response=(schema:unknown)=>({description:'Success',content:content(schema)});
  const errors={'400':{description:'Invalid input'},'401':{description:'Unauthenticated'},'403':{description:'Forbidden'},'500':{description:'Internal error'}};
  const id={name:'id',in:'path',required:true,schema:{type:'string',format:'uuid'}};
  const q=(name:string,schema:unknown)=>({name,in:'query',required:false,schema});
  const read={'x-required-permissions':[resource.permission]};
  const write={'x-required-permissions':[resource.permission,writePermission]};
  paths[base]={
   get:{...read,parameters:[q('limit',{type:'integer',minimum:1,maximum:100}),q('offset',{type:'integer',minimum:0,maximum:10000}),q('sort',{type:'string',enum:resource.fields.filter(f=>f.sortable).map(f=>f.id)}),q('filterField',{type:'string',enum:resource.fields.filter(f=>f.filterable&&f.kind==='text').map(f=>f.id)}),q('filterValue',{type:'string',maxLength:256})],responses:{'200':response({type:'object',properties:{records:{type:'array',items:rec,maxItems:100}}}),...errors}},
   post:{...write,requestBody:{required:true,content:content(values)},responses:{'201':response(rec),...errors}},
  };
  paths[base+'/{id}']={
   get:{...read,parameters:[id],responses:{'200':response(rec),'404':{description:'Not found'},...errors}},
   put:{...write,parameters:[id],requestBody:{required:true,content:content({type:'object',additionalProperties:false,required:['revision','values'],properties:{revision:rev,values}})},responses:{'200':response(rec),'409':{description:'Conflict'},...errors}},
   delete:{...write,parameters:[id,{...q('revision',rev),required:true}],responses:{'204':{description:'Deleted'},'409':{description:'Conflict'},...errors}},
  };
 }
 return {openapi:'3.1.0',info:{title:'Resource API',version:'0.1.0'},paths};
}
