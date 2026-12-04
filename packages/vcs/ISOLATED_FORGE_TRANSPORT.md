# Isolated public HTTPS forge transport

Linux-only, opt-in successor to the provider-neutral observation pilot.
The constructor binds a trusted executable, forge instance, tenant,
repository, exact HTTPS URL, provider label and finite timeout. It rejects
all caller environment overrides and mismatched scope. Git runs without a
shell in a fresh working directory with minimal environment, disabled Git
system/global config, disabled credential helpers and prompt, HTTPS-only
protocol, TLS verification and no HTTP redirects. Each output stream is
capped at 1 MiB; overflow or cancellation terminates the process group.
Errors return no observations and do not include subprocess diagnostics.

This is an anonymous public-repository reader only. The operator must trust
the executable, host filesystem and repository configuration; provider labels
are not identity proofs. This is not an OS/network sandbox. DNS and TLS trust
remain host policy; private credentials, cgroup containment and network
egress restrictions require separate review. No runtime wiring or writes.
Existing default GitForgeRefReader remains unchanged.

Qualification on Contabo, Go 1.25.11:
- missing implementation RED SHA256 92ee11a85d323a757b70b0501b603e0b4c1997cfd3a5102f7bb5c764f1bdf95d
- 30 reported VCS passes, zero skips, go vet; GREEN SHA256
  b228e450065a7cdfe6e057a856c55cd018a6860075b192d51065643b3a1d96fb
- real anonymous Git HTTPS probe for the pinned Nuggit main and #1 refs;
  no GitHub REST calls or inherited credentials; SHA256
  81f462d7af8843d2ade86f730e7d97a1c409d6c607821519e3d3c3f9f48575b6
- prior gateway and Rust evidence preserved; no new full gateway run
