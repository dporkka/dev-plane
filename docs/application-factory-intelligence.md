# Advisory intelligence capability planning

The shared version-1 manifest accepts 20 additional intelligence capability IDs.
They describe prerequisites, not runtime implementations. The catalog and planner
expose identical dependencies; generation must reject unqualified capabilities.

| Group | Capabilities |
|---|---|
| Acquisition | data-source-registry, source-governance, acquisition-budget, governed-acquisition, governed-enrichment |
| Observation | observation-history, entity-resolution, saved-searches, change-monitoring, monitor-notifications |
| Commerce | economic-intelligence, supplier-catalog, procurement-comparison, affiliate-directory, affiliate-reconciliation |
| Application compositions | market-intelligence, price-comparison, competitive-intelligence, infrastructure-procurement, comparison-screens |

Example manifest (planning only):

```json
{"version":1,"name":"market-intelligence","backend":"go","ui":"syntyr","database":"postgres","deployment":"local","capabilities":["market-intelligence","comparison-screens","procurement-comparison","affiliate-reconciliation"]}
```

Runtime admission is separate: require a versioned, licensed implementation and
independent qualification. No provider is authorized by planning. Do not acquire,
retain, publish or enrich source data without explicit scope, current rights,
tenant isolation, provenance, revocation and bounded budget authorization.
Reuse the existing authorization, jobs, metering, notifications, audit and
commercial capabilities. Economic estimates are advisory; no purchase, payout,
or other external action may be inferred from a plan. Private implementations,
source data, credentials and provenance records must not enter public artifacts.

Future implementations should use one shared typed contract across CLI, API,
MCP and configuration formats, with contract parity tests before admission.
