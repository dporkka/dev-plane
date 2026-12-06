import type {Pool} from 'pg';
import type {Membership,VerifiedIdentity} from './identity.js';
import {withTenant} from './postgres.js';

type MembershipRow={active:boolean;permissions:string[]};
/** A read-only, uncached membership authority for one role per tenant member.
 * Each lookup observes a fresh statement snapshot. Revocation affects subsequent
 * requests; this is not an atomic revocation fence for already in-flight writes. */
export class PostgresMembershipStore {
 constructor(private readonly pool:Pool){}
 async lookup(identity:VerifiedIdentity):Promise<Membership|null>{
  return withTenant(this.pool,identity.tenantId,async client=>{
   const result=await client.query<MembershipRow>(
    'SELECT m.active, ARRAY(SELECT p.permission FROM foundation_role_permissions p WHERE p.tenant_id=m.tenant_id AND p.role_id=m.role_id ORDER BY p.permission COLLATE "C" LIMIT 257) AS permissions '+
    'FROM foundation_memberships m WHERE m.tenant_id=$1 AND m.issuer=$2 AND m.subject=$3',
    [identity.tenantId,identity.issuer,identity.subject]);
   const row=result.rows[0];
   if(!row||!row.active||row.permissions.length>256)return null;
   return {issuer:identity.issuer,subject:identity.subject,tenantId:identity.tenantId,active:true,permissions:row.permissions};
  });
 }
}
