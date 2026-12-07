# Qualification: approval to worker execution

Set DEV_PLANE_WORKER_TRACING=1 to export the worker spans to local stdout.
It is off by default and does not configure an external collector. The approval
path carries W3C trace context, not baggage, across JetStream. Worker spans report
queue age from broker metadata (including redelivery delay) separately from
scheduler admission and execution. A missing trace header still permits processing.
Trace headers do not authorize a task. The tracing change does not alter lease
replay, approval, or ACK policy.

Run the events, API handler and worker packages with the race detector. Set
DEV_PLANE_DISPOSABLE_TEST_NATS_URL only for a dedicated local JetStream instance
to additionally verify actual publish, delivery, parent ID and queue-age evidence.
