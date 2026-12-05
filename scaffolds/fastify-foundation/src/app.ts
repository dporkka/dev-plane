import Fastify,{type FastifyRequest} from 'fastify';
import {defineResource,type Resource} from './resource.js';
import {registerResourceRoutes,type CrudBinding} from './crud.js';

export type Principal=Readonly<{tenantId:string;permissions:readonly string[]}>;
export type Authenticator=(request:FastifyRequest)=>Promise<Principal|null>;
export type AppOptions=Readonly<{resources?:readonly Resource[];crud?:readonly CrudBinding[];authenticate?:Authenticator}>;

/** A minimal modular monolith. External authentication is an explicit
 * trusted server-side adapter, never an HTTP header or client-provided tenant. */
export function buildApp(options:AppOptions={}){
  const resources=[...(options.resources??[]),...(options.crud??[]).map(binding=>binding.resource)].map(defineResource);
  if (new Set(resources.map(r=>r.id)).size!==resources.length) throw new Error('duplicate resource');
  const app=Fastify({logger:false,bodyLimit:65536,requestTimeout:15000});
  app.get('/health',async()=>({status:'ok'}));
  app.get('/api/v1/resources',async(request,reply)=>{
    reply.header('cache-control','private, no-store');
    const principal=await options.authenticate?.(request);
    if(!principal||!principal.tenantId||!Array.isArray(principal.permissions)) return reply.code(401).send({error:'unauthenticated'});
    return {resources:resources.filter(r=>principal.permissions.includes(r.permission))};
  });
  for(const binding of options.crud??[])registerResourceRoutes(app,binding,options.authenticate);
  app.setErrorHandler((error,_request,reply)=>{
    const code=typeof error==='object'&&error!==null&&'code' in error?error.code:undefined;
    if(code==='FST_ERR_CTP_INVALID_JSON_BODY'||code==='FST_ERR_CTP_EMPTY_JSON_BODY')return reply.code(400).send({error:'invalid_input'});
    if(code==='FST_ERR_CTP_BODY_TOO_LARGE')return reply.code(413).send({error:'body_too_large'});
    return reply.code(500).send({error:'internal_error'});
  });
  return app;
}
