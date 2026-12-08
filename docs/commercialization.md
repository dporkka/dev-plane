# Dev Plane: open-source project and managed deployment pilot

**Status:** Proposed commercial pilot; not a generally available hosted service. All prices and future capabilities below are hypotheses, not existing service commitments.

## Product

Dev Plane is a self-hostable, vendor-neutral AI development control plane. Turn a task into an isolated branch, implementation, tests, review and a pull request, with explicit approval and deployment gates. Bring your own model provider and retain control over repositories, credentials and execution environments.

- [Get started with the open-source project](../README.md#quick-start)
- [Understand the architecture and its limitations](architecture.md)
- [Contact the maintainer on GitHub](https://github.com/dporkka) to discuss a managed deployment pilot. Do not post private repository details, credentials or customer data in public issues.

## Open-source commitment

The current repository remains MIT licensed. Existing MIT-licensed functionality remains available under that license; self-hosting must not require a commercial subscription. The community edition includes the execution engine, integrations, workspace providers, orchestration, core authorization, audit logging, approval gates, and existing UI and API. Fixes necessary for safe use of those features belong in the open project.

Commercial services may use the same public interfaces and separately developed, rights-cleared extensions. Potential commercial capabilities include managed upgrades and operations, fleet administration, organization-wide reporting, dedicated deployments and contracted support. These are future offerings, not a promise of current functionality. No license change, mandatory telemetry, hosted-service dependency or artificial execution quota is proposed for community deployments.

Do not publish customer data, proprietary workflows, credentials, internal infrastructure configuration or third-party code without verified distribution rights. Separate private service development from the public repository. Preserve copyright notices and audit dependency licenses and contributor rights before distribution.

## Founding customer pilot

**Audience:** small engineering teams and software agencies with several active repositories and a recurring backlog of well-scoped maintenance work.

**Offer:** a 30-day, paid, customer-controlled deployment pilot, subject to readiness and an agreed scope.

| Proposed package | USD/month | Scope |
| --- | ---: | --- |
| Community | 0 | Self-hosted; community support, own infrastructure and model costs |
| Founding team | 250 | Guided installation, one team, up to three agreed repositories, weekly review |
| Founding business | 500 | Guided installation, up to five agreed repositories, weekly review and prioritized troubleshooting |

Pilot prices are test offers, not published checkout prices or contractual service-level guarantees. Infrastructure and model usage are paid by the customer directly (BYOK/BYO infrastructure), unless separately agreed. Set explicit budget and concurrency caps; stop work at the cap rather than automatically purchasing capacity. No automatic renewals, unlimited usage, production deploy authority, or uptime guarantees during the pilot. Confirm scope and acceptance in writing before any payment or repository access.

Start with three to five teams. Begin with disposable or non-production repositories, least-privilege GitHub installations, no production secrets and human approval for changes. A paid pilot must not be interpreted as authorization to host arbitrary untrusted workloads.

### Potential future cloud plans (not available)

Developer $29/month; Team $149/month; Business $499/month; Enterprise custom. Meter compute and model consumption separately, validate willingness to pay and unit economics first, and do not enable public checkout until the applicable security and service-readiness gates pass.

## Demonstration and evaluation

Use a disposable repository with a known failing test. Create a scoped task, inspect the generated plan, approve permitted actions, execute in an isolated workspace, run tests, review the diff, and open a draft PR. Confirm an attempted disallowed action is denied and recorded. Leave merge and deployment to the existing human/protected release process. The [quick start](../README.md#quick-start) is for development; it is not proof of production isolation.

Record exact source revision, environment, provider/model, task type, baseline, completed tasks, accepted PRs, regressions, elapsed time, human intervention minutes, model/compute costs and failure reasons. Compare with a manual or existing-tool baseline on similar tasks. Use sanitized aggregate results only with permission. Do not claim savings, reliability or security guarantees before collecting evidence.

## Admission gates

Before any external pilot with real source code:

- [ ] Verify exact revision and required tests, including actual runtime isolation, restricted egress, credential boundaries and cleanup.
- [ ] Verify organization isolation, scoped repository access, authorization at every execution boundary, revocation and audit coverage.
- [ ] Verify budget/concurrency limits, cancellation, crash recovery and terminal task outcomes.
- [ ] Verify secret handling, retention/deletion, backup/restore, incident response and customer-controlled rollback.
- [ ] Obtain independent review of the exact deployment and an agreed customer scope, support terms and privacy terms.
- [ ] Confirm licenses, third-party dependencies and rights for every shipped artifact.

Before a multi-tenant hosted service: additionally qualify adversarial tenant separation, resource admission, billing reconciliation, metering idempotency, usage limits, availability, operational monitoring and abuse response. Do not accept untrusted customer workloads before this gate passes.

## Validation milestone

Run at least ten qualified discovery conversations. Seek three paid pilots, at least two renewals, and positive contribution margin after model, compute and direct support costs. These are decision thresholds, not forecasts. Track onboarding time, accepted task rate, cost per accepted task, support hours, paid conversion and renewal. If demand or economics fail, retain the OSS project for its internal value and avoid building a full hosted SaaS.

## Roadmap

1. Document the boundary and publish a repeatable non-production demonstration.
2. Collect permissioned benchmark evidence and resolve all pilot admission blockers.
3. Conduct discovery and negotiate scoped, customer-controlled paid pilots.
4. Validate retention and costs before investing in commercial cloud infrastructure.
5. Design separate private service components only when paid demand justifies them.

No infrastructure provisioning, spend, payment collection, production deployment or outbound customer communication is authorized by this document.
