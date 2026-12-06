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
