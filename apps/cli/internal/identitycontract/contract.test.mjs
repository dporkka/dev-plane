import { readFileSync } from "node:fs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { resolvePrincipal } from "./contract.mjs";

const cases = JSON.parse(readFileSync(new URL("./vectors.json",import.meta.url),"utf8"));
for (const c of cases) test(c.name,()=>{
  const p=resolvePrincipal(c.input);
  assert.equal(p!==null,c.allow);
  if (c.allow) assert.deepEqual(p,{issuer:c.input.identity.issuer,subject:c.input.identity.subject,tenant:c.input.policy.tenant,sessionId:c.input.session.id});
});
