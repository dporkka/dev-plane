import type {Pool,PoolClient} from 'pg';

const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** Tenant context is supplied by trusted application code after identity and
 * membership authorization. The runtime database role must be a non-owner
 * without BYPASSRLS or superuser privilege. Never expose this callback or
 * arbitrary SQL to an untrusted caller. The pool is owned by the caller. */
export async function withTenant<T>(pool:Pool,tenantId:string,work:(client:PoolClient)=>Promise<T>):Promise<T>{
  if(typeof tenantId!=='string'||!uuid.test(tenantId)) throw new Error('invalid tenant');
  const client=await pool.connect();
  let discard=false;
  try{
    await client.query('BEGIN');
    await client.query("select set_config('foundation.tenant_id', $1, true)",[tenantId]);
    const result=await work(client);
    await client.query('COMMIT');
    return result;
  }catch(error){
    // If commit failed the result may be ambiguous; never automatically retry.
    try{await client.query('ROLLBACK');}catch{discard=true;}
    throw error;
  }finally{
    client.release(discard);
  }
}
