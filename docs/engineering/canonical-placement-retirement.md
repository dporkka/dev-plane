# Canonical placement: hold until verified retirement

The worker refuses canonical placement configuration while its trusted lifecycle
adapter is unwired. Normal workers without canonical settings are unchanged. Do
not remove the startup check just to admit a pilot.

For a worker running against the existing canonical controller, the pin must
bind the exact run, local workspace, provider and reservation fence. It must
survive controller restart and lease expiry, and protect all host processes
launched for that run. An ambiguous pin response is a stop, not an instruction
to launch or acquire a replacement.

Retirement must prevent new launches, obtain independent host evidence that the
pinned workload has stopped, and submit that evidence through the existing
controller's retirement path. A normal callback return, acknowledgment, timer
expiry, or missing process is not sufficient. Do not send an ordinary reservation
release on this path. Unconfirmed retirement requires reconciliation against the
same fence.

The tests in this change use synthetic custody. Before enabling the repository
pilot for Cloud #1500, qualify the actual controller pin and settlement, trusted
host containment and terminal receipt on the exact candidate. Keep both host
resource guards, verify denial on authority loss, and show that a delayed child
process keeps its capacity pinned.
