import Fastify,{type FastifyRequest} from 'fastify';
import {defineResource,type Resource} from './resource.js';

export type Principal=Readonly<{tenantId:string;permissions:readonly string[]}>;
type Authenticator=(request:FastifyRequest)=>Promise<Principal|null>;
export type AppOptions=Readonly<{resources?:readonly Resource[];authenticate?:Authenticator}>;

/** A minimal modular monolith. External authentication is an explicit
 * trusted server-side adapter, never an HTTP header or client-provided tenant. */
export function buildApp(options:AppOptions={}){
  const resources=(options.resources??[]).map(defineResource);
  if (new Set(resources.map(r=>r.id)).size!==resources.length) throw new Error('duplicate resource');
  const app=Fastify({logger:false,bodyLimit:65536,requestTimeout:15000});
  app.get('/health',async()=>({status:'ok'}));
  app.get('/api/v1/resources',async(request,reply)=>{
    reply.header('cache-control','private, no-store');
    const principal=await options.authenticate?.(request);
    if(!principal||!principal.tenantId||!Array.isArray(principal.permissions)) return reply.code(401).send({error:'unauthenticated'});
    return {resources:resources.filter(r=>principal.permissions.includes(r.permission))};
  });
  app.setErrorHandler((_error,_request,reply)=>reply.code(500).send({error:'internal_error'}));
  return app;
}
