import type {Authenticator} from './app.js';

const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const permission=/^[a-z][a-z0-9_-]{0,63}:[a-z][a-z0-9_-]{0,63}$/;
export type VerifiedIdentity=Readonly<{issuer:string;subject:string;tenantId:string}>;
export type Membership=Readonly<VerifiedIdentity & {active:boolean;permissions:readonly string[]}>;

/** Verification and membership lookup are separate trusted server adapters.
 * Neither a client header nor an external identity claim can grant membership.
 * Provider-specific signature, issuer, audience, expiry and session checks
 * belong to verify; permissions are taken only from the membership authority. */
export function membershipAuthenticator(
 verify:(request:Parameters<Authenticator>[0])=>Promise<VerifiedIdentity|null>,
 lookup:(identity:VerifiedIdentity)=>Promise<Membership|null>,
):Authenticator {
 return async request=>{
  const identity=await verify(request);
  if(!identity||typeof identity.issuer!=='string'||!identity.issuer||identity.issuer.length>512||
     typeof identity.subject!=='string'||!identity.subject||identity.subject.length>512||
     typeof identity.tenantId!=='string'||!uuid.test(identity.tenantId))return null;
  const bound=Object.freeze({issuer:identity.issuer,subject:identity.subject,tenantId:identity.tenantId});
  const membership=await lookup(bound);
  if(!membership||membership.active!==true||membership.issuer!==bound.issuer||membership.subject!==bound.subject||
     membership.tenantId!==bound.tenantId||!Array.isArray(membership.permissions)||membership.permissions.length>256||
     !membership.permissions.every(p=>typeof p==='string'&&permission.test(p)))return null;
  return Object.freeze({tenantId:bound.tenantId,permissions:Object.freeze([...membership.permissions])});
 };
}
