---
id: ai-architecture-scheduler
label: likely_ai
bucket: ai
split: test
source: generated
license: generated for this eval
generator: openai/gpt-5-mini via OpenRouter chat completions, 2026-12-28
words: 200
notes: Architecture document section, terse and full of terms. Added for the clarity eval: a worker becomes a node. Prompt was Write the section of an architecture document that explains how a job scheduler hands out work and what happens when a machine dies. About 200 words. Output only the section, nothing else.
---
Work distribution and failure handling

The scheduler maintains a global work queue and a task state store. Workers poll for work and receive tasks as short-lived leases (token + expiry). On lease grant the scheduler marks task state as ASSIGNED and records worker id and lease expiry. Workers ack receipt, begin execution, and periodically heartbeat with progress and renewed leases. Tasks should be idempotent or support checkpointing to enable safe retries.

Machine death detection and recovery

The scheduler detects machine failure via missed heartbeats and lease expirations. When a worker misses N consecutive heartbeats or its lease expires, the scheduler marks the node UNHEALTHY and transitions its ASSIGNED tasks to RECOVERABLE. For tasks with checkpoints or replicated state, the scheduler schedules resume-from-checkpoint on other healthy workers. For non-checkpointed tasks the scheduler enqueues them for restart, incrementing a retry counter and applying backoff; excessive failures route tasks to a FAILED state and alert operators. The scheduler also blacklists the dead node and triggers resource reclamation and load-balancer updates. State transitions and reassignments are recorded atomically in the task state store to ensure consistency and avoid duplicate execution. Metrics and alerts surface failure rates and recovery latency to operations teams for investigation.
