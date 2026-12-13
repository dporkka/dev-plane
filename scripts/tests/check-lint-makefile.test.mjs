import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");

test("Go lint Makefile expands shell loop variables and retains fail-closed exit", () => {
  const result = spawnSync("make", ["-n", "lint-go", "GO_PACKAGES=packages/agent-runtime", "GO_APPS="], {
    cwd: root,
    encoding: "utf8",
    timeout: 15_000,
  });
  assert.equal(result.status, 0, result.stderr);
  const plan = result.stdout;
  assert.match(plan, /for mod in packages\/agent-runtime\s*; do/);
  assert.match(plan, /echo "  --> \$mod"/);
  assert.match(plan, /cd "\$mod" && golangci-lint run --config/);
  assert.match(plan, /if \[ "\$failed" -ne 0 \]; then/);
  assert.match(plan, /exit 1;/);
  assert.doesNotMatch(plan, /cd "od"/);

  const ratchet = spawnSync("make", ["-n", "lint-go", "GO_PACKAGES=packages/agent-runtime", "GO_APPS=", "LINT_BASE_REV=abc123"], {
    cwd: root,
    encoding: "utf8",
    timeout: 15_000,
  });
  assert.equal(ratchet.status, 0, ratchet.stderr);
  assert.match(ratchet.stdout, /--new-from-rev="abc123" --whole-files/);
  assert.match(ratchet.stdout, /if \[ "\$failed" -ne 0 \]; then/);
});

test("explicit module lists avoid Go discovery during Makefile dry-run", async () => {
  const {mkdtempSync,writeFileSync,existsSync,rmSync} = await import("node:fs");
  const {tmpdir} = await import("node:os");
  const d=mkdtempSync(resolve(tmpdir(),"lint-make-probe-"));
  try {
    const marker=resolve(d,"go-called");
    writeFileSync(resolve(d,"go"),'#!/bin/sh\nprintf called > "$MAKE_DISCOVERY_PROBE"\nexit 1\n',{mode:0o700});
    const result=spawnSync("make",["-n","lint-go","GO_PACKAGES=packages/agent-runtime","GO_APPS="],{
      cwd:root,encoding:"utf8",timeout:3000,env:{...process.env,PATH:d+":"+process.env.PATH,MAKE_DISCOVERY_PROBE:marker}
    });
    assert.equal(result.status,0,result.stderr);
    assert.equal(existsSync(marker),false,"explicit module lists must not invoke go list");
    assert.match(result.stdout,/exit 1;/);
  } finally {rmSync(d,{recursive:true,force:true});}
});

test("worker development and release build use the complete Go package", () => {
  for(const [target,command] of [["dev-worker","run"],["build-worker","build"]]) {
    const result=spawnSync("make",["-n",target,"GO_MODULES=","GO_PACKAGES=packages/agent-runtime","GO_APPS=apps/worker"],{
      cwd:root,encoding:"utf8",timeout:3000
    });
    assert.equal(result.status,0,result.stderr);
    assert.ok(result.stdout.split("\n").some(line=>line.includes("go "+command)&&line.includes("./cmd/worker")));
    assert.doesNotMatch(result.stdout,/cmd\/worker\/main\.go/);
  }
});
