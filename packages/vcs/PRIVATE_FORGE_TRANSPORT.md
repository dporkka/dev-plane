# Private Git read-only qualification

Opt-in Linux reader for a trusted exact tenant, forge instance, repository
HTTPS URL, and credential ID. Accepts a non-refreshable bearer credential
only at construction; the reader does not acquire or refresh it. Requires
a trusted Git executable and optional trusted certificate bundle. Caller
must enforce credential authorization, expiry, rotation, and revocation.

A fresh private workspace on verified tmpfs carries Git configuration with
mode 0600, in a mode 0700 directory; no token in argv or inherited environment.
Git config/helpers and protocols are restricted, redirects disabled, TLS
verification required, subprocess deadline and output limits retained.
Normal cleanup removes the temporary workspace. A killed parent may leave
a private file; tmpfs can be swapped, and the same OS identity/root can read
the file or process memory. This is not a sandbox or a secret manager.
Production use requires isolated worker identities, lifecycle cleanup,
network/CA policy, and independently reviewed credential provisioning.
The bearer is held in memory until reader disposal; no claim of zeroization.

Actual Git 2.53 against local TLS smart-HTTP advertisement fixture proves
credential use, exact ref reading, rejected wrong tenant/credential, and
redirect rejection. No live private repository or real credential used.
Advisory named-ref results do not prove complete repository visibility or
authorize changes. No production wiring, writes, or automatic recovery.
