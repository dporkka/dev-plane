import assert from 'node:assert/strict';
import {test} from 'node:test';
import {defineResource} from '../src/resource.js';
import {adminModel,renderAdminPreview} from '../src/admin.js';
const resource=defineResource({id:'assets',permission:'assets:read',fields:[
 {id:'name',kind:'text',filterable:true,sortable:true},
 {id:'quantity',kind:'number',filterable:false,sortable:true},
 {id:'active',kind:'boolean',filterable:false,sortable:false},
 {id:'acquired',kind:'date',filterable:false,sortable:true},
]});
const record={id:'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',revision:2,values:{name:'<img src=x onerror=alert(1)>',quantity:12,active:true,acquired:'2026-12-05'}};
test('admin model derives typed controls and suppresses unauthorized actions',()=>{
 const spec={resource,writePermission:'assets:write'};
 assert.equal(adminModel(spec,[],[record]),null);
 const reader=adminModel(spec,['assets:read'],[record],record)!;
 assert.equal(reader.canWrite,false);
 assert.deepEqual(reader.fields.map(f=>f.control),['text','number','checkbox','date']);
 assert.equal(reader.selected?.revision,2);
 const writer=adminModel(spec,['assets:read','assets:write'],[record],record)!;
 assert.equal(writer.canWrite,true);
});
test('standalone preview escapes data, exposes labels, and has no mutation transport',()=>{
 const model=adminModel({resource,writePermission:'assets:write'},['assets:read','assets:write'],[record],record)!;
 const html=renderAdminPreview(model);
 assert.ok(html.includes('&lt;img src=x onerror=alert(1)&gt;'));
 assert.ok(!html.includes('<img'));
 assert.ok(html.includes('<label for="field-name">'));
 assert.ok(html.includes('type="checkbox"'));
 assert.ok(!html.includes('<form'));
 assert.ok(!html.includes('<script'));
});
