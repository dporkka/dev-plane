import type {FastifyRequest} from 'fastify';
import type {VerifiedIdentity} from './identity.js';

export type IdentityProvider='nuauth'|'clerk'|'neon-auth'|'supabase-auth';
type Verifier=(request:FastifyRequest)=>Promise<VerifiedIdentity|null>;
export type ProviderAdapter=Readonly<{issuer:string;verify:Verifier}>;
/** Only trusted server configuration chooses an adapter. No provider token
 * parsing or signature validation is implemented here; each adapter must
 * independently validate its configured issuer/audience/session. */
export function selectIdentityVerifier(provider:IdentityProvider,adapters:Partial<Record<IdentityProvider,ProviderAdapter>>):Verifier{
 if(!['nuauth','clerk','neon-auth','supabase-auth'].includes(provider)||!Object.hasOwn(adapters,provider))throw new Error('identity adapter unavailable');
 const adapter=adapters[provider];
 if(!adapter||typeof adapter.issuer!=='string'||!adapter.issuer||adapter.issuer.length>512||typeof adapter.verify!=='function')throw new Error('invalid identity adapter');
 const {issuer,verify}=adapter;
 return async request=>{
  const identity=await verify(request);
  return identity&&identity.issuer===issuer?identity:null;
 };
}
