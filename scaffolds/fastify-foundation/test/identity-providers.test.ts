import assert from 'node:assert/strict';
import {test} from 'node:test';
import {selectIdentityVerifier} from '../src/identity-providers.js';

test('identity adapter selection is explicit and missing configurations fail closed',()=>{
 assert.throws(()=>selectIdentityVerifier('clerk',{}));
 assert.throws(()=>selectIdentityVerifier('nuauth',{nuauth:{issuer:'',verify:async()=>null}}));
});
