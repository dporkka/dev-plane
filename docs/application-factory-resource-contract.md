# Advisory resource contracts (v1)

The existing application-factory CLI validates declarative module and resource
metadata through the shared repoprotocol factoryspec package. This does not
generate source, select a provider, grant private-source access, create an
application, access a database, or authorize execution.

```sh
application-factory validate-resource-contract < docs/examples/resource-crm.json
```

The v1 JSON document has exactly version, modules, and resources. Modules have
an id and an explicit requires array. Every resource has an id, a module id,
tenant_scoped set to true, and an ordered array of fields. Fields have an id,
kind and explicit required boolean. Allowed kinds are string, text, integer,
decimal, boolean, date, datetime, email, url and uuid. Built-in identity,
tenant, timestamps and revision fields are not user-declarable. IDs are
bounded lowercase identifiers; unknown fields and non-declarative extensions
are rejected. The validator limits input to 128 KiB, 64 modules, 128 resources
and 64 fields per resource. It rejects cycles, unknown module dependencies,
duplicate definitions, unscoped resources and invalid JSON. Errors do not echo
input values. Modules are returned in deterministic dependency order and
resources in lexical order; field order is preserved.

This is deliberately an advisory schema boundary, not a portable SQL or
authorization engine. A backend must separately qualify identifier mapping,
field semantics, scope enforcement, RLS, permissions, schema evolution,
migration plans, API contracts and browser behavior before generation. Do not
treat validation as provider admission or an execution grant. The stack advisor
continues to support equivalent JSON and TOML stack choices; this resource
contract is JSON v1 only. API/MCP exposure remains a separate authenticated
integration task.

## Version 2 advisory relationships and role grants

Version 2 retains all v1 resource/module rules and requires four additional
keys: `relationships`, `roles`, `default_access` (exactly `deny`), and
`policies`. All three arrays must be explicitly present (empty is valid).
Version 1 continues to reject those keys. These additions remain plan-only.

A relationship names `source_resource`, `source_field` (a declared UUID
field), `target_resource`, and `on_delete` (exactly `restrict`). Each source
field may have at most one relationship. Both resources must be declared and
tenant-scoped. The target identity is conceptually a UUID; a provider must
prove that assumption and enforce a tenant-bound composite foreign key.
This validator does not generate or enforce database constraints.

Roles are unique lowercase slugs. A policy has `resource`, `action` (read,
create, update, or delete), and a nonempty unique array of declared `roles`.
At most one policy exists per resource/action pair; missing grants mean deny
in the proposed contract. There is no wildcard, executable predicate, role
inheritance, or global privilege. Roles are declarations, not verified tenant
memberships. No runtime permission or access is granted. Actual tenant scope,
role binding, route enforcement, and foreign-key integrity require separate
native provider qualification. Empty lists may be omitted in the plan output.
The output sorts roles, relationships and policies deterministically.
