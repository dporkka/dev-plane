/** Original, framework-neutral metadata for generated grids and forms. No
 * database access or authorization is implied by a field declaration. */
export type Field = Readonly<{id:string; kind:'text'|'number'|'boolean'|'date'; filterable:boolean; sortable:boolean}>;
export type Resource = Readonly<{id:string; permission:string; fields:readonly Field[]}>;
const identifier = /^[a-z][a-z0-9_-]{0,63}$/;
const permission = /^[a-z][a-z0-9_-]{0,63}:[a-z][a-z0-9_-]{0,63}$/;
export function defineResource(input: Resource): Resource {
  if (!identifier.test(input.id) || !permission.test(input.permission) || input.fields.length===0 || input.fields.length>64) throw new Error('invalid resource');
  const seen=new Set<string>();
  const fields=input.fields.map(field=>{
    if (!identifier.test(field.id) || seen.has(field.id) || !['text','number','boolean','date'].includes(field.kind) || typeof field.filterable!=='boolean' || typeof field.sortable!=='boolean') throw new Error('invalid resource field');
    seen.add(field.id);
    return Object.freeze({id:field.id,kind:field.kind,filterable:field.filterable,sortable:field.sortable});
  });
  return Object.freeze({id:input.id,permission:input.permission,fields:Object.freeze(fields)});
}

export function isBoundedText(value:unknown):value is string {
 return typeof value==='string'&&value.length<=256&&!value.includes('\0')&&!/[\uD800-\uDFFF]/u.test(value);
}

type GridQuery = Readonly<{limit:number;offset:number;sort?:string;filter?:Readonly<{field:string;value:string}>}>;
function object(input:unknown,keys:readonly string[]): Record<string,unknown> {
  if (typeof input!=='object' || input===null || Array.isArray(input) || ![Object.prototype,null].includes(Object.getPrototypeOf(input)) || Object.keys(input).some(key=>!keys.includes(key))) throw new Error('invalid query shape');
  return input as Record<string,unknown>;
}
/** An allowlisted, bounded descriptor; deliberately not a SQL generator.
 * A future store must bind values and enforce authorization/RLS independently. */
export function compileGridQuery(resource:Resource,input:unknown):GridQuery {
  const raw=object(input,['limit','offset','sort','filter']);
  const limit=raw.limit??25, offset=raw.offset??0;
  if (typeof limit!=='number'||!Number.isInteger(limit)||limit<1||limit>100||typeof offset!=='number'||!Number.isInteger(offset)||offset<0||offset>10000) throw new Error('invalid pagination');
  const result:{limit:number;offset:number;sort?:string;filter?:{field:string;value:string}}={limit,offset};
  if (raw.sort!==undefined) {
    const sort=raw.sort;
    if (typeof sort!=='string'||!resource.fields.some(f=>f.id===sort&&f.sortable)) throw new Error('unsupported sort');
    result.sort=sort;
  }
  if (raw.filter!==undefined) {
    const filter=object(raw.filter,['field','value']);
    const field=filter.field, value=filter.value;
    if (typeof field!=='string'||!isBoundedText(value)||!resource.fields.some(f=>f.id===field&&f.filterable&&f.kind==='text')) throw new Error('unsupported filter');
    result.filter={field,value};
  }
  return result;
}
