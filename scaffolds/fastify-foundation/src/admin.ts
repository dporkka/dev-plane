import {defineResource,type Field} from './resource.js';
import {validateValues,type CrudSpec,type StoredRecord} from './crud.js';

type Control='text'|'number'|'checkbox'|'date';
type AdminField=Readonly<{id:string;label:string;control:Control;required:boolean;filterable:boolean;sortable:boolean}>;
export type AdminModel=Readonly<{resource:string;fields:readonly AdminField[];canWrite:boolean;records:readonly StoredRecord[];selected?:StoredRecord}>;
const permission=/^[a-z][a-z0-9_-]{0,63}:[a-z][a-z0-9_-]{0,63}$/;
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
/** This is presentation metadata, not authorization. Callers must obtain
 * records from the authenticated resource API, never from an arbitrary store.
 * Only the validated schema's fields reach the view. */
export function adminModel(spec:CrudSpec,permissions:readonly string[],records:readonly StoredRecord[],selected?:StoredRecord):AdminModel|null{
 const resource=defineResource(spec.resource);
 if(!permission.test(spec.writePermission)||resource.permission===spec.writePermission)throw new Error('distinct write permission required');
 if(!permissions.includes(resource.permission))return null;
 if(records.length>100)throw new Error('admin page too large');
 const checked=(record:StoredRecord):StoredRecord=>{
  if(typeof record.id!=='string'||!uuid.test(record.id)||!Number.isSafeInteger(record.revision)||record.revision<1||record.revision>2147483646)throw new Error('invalid record');
  return {id:record.id,revision:record.revision,values:validateValues(resource,record.values)};
 };
 const fields=resource.fields.map((field:Field):AdminField=>({id:field.id,label:field.id.replace(/[-_]/g,' '),control:field.kind==='boolean'?'checkbox':field.kind==='number'?'number':field.kind==='date'?'date':'text',required:field.kind!=='boolean',filterable:field.filterable,sortable:field.sortable}));
 return {resource:resource.id,fields,canWrite:permissions.includes(spec.writePermission),records:records.map(checked),...(selected?{selected:checked(selected)}:{})};
}
const escape=(value:unknown)=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]??c));
/** Standalone, non-networked preview of generated admin surfaces. It contains
 * no forms, scripts, network URLs or mutation actions. A real client must
 * bind the authenticated CRUD transport and handle CSRF as appropriate. */
export function renderAdminPreview(model:AdminModel):string{
 const title=escape(model.resource);
 const columns=model.fields.map(field=>'<th scope="col">'+escape(field.label)+'</th>').join('');
 const rows=model.records.map(record=>'<tr>'+model.fields.map(field=>'<td>'+escape(record.values[field.id])+'</td>').join('')+'</tr>').join('');
 const selected=model.selected;
 const detail=selected?'<h2>Record details</h2><dl>'+model.fields.map(f=>'<dt>'+escape(f.label)+'</dt><dd>'+escape(selected.values[f.id])+'</dd>').join('')+'</dl>':'';
 const controls=model.fields.map(f=>{
  const v=selected?.values[f.id];
  const input='field-'+escape(f.id);
  const attributes=f.control==='checkbox'?(v===true?' checked':''):v!==undefined?' value="'+escape(v)+'"':'';
  return '<p><label for="'+input+'">'+escape(f.label)+'</label> <input id="'+input+'" type="'+escape(f.control)+'"'+attributes+(model.canWrite?'':' disabled')+'></p>';
 }).join('');
 return '<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta http-equiv="Content-Security-Policy" content="default-src \'none\'; style-src \'unsafe-inline\'; form-action \'none\'; base-uri \'none\'"><title>'+title+' resource preview</title><style>body{font:1rem system-ui;margin:1rem;max-width:72rem}table{border-collapse:collapse;width:100%}th,td{padding:.5rem;text-align:left;border:1px solid #bbb;overflow-wrap:anywhere}label{display:inline-block;min-width:7rem}fieldset{margin-top:1rem}dd{overflow-wrap:anywhere}</style></head><body><main><h1>'+title+'</h1><p>Offline preview — no changes are submitted.</p><h2>Records</h2><table><thead><tr>'+columns+'</tr></thead><tbody>'+rows+'</tbody></table>'+detail+'<fieldset><legend>'+(selected?'Edit preview':'Create preview')+'</legend>'+controls+'<button type="button" disabled>Save (preview only)</button></fieldset></main></body></html>';
}
