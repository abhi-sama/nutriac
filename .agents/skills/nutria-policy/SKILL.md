---
name: nutria-policy
description: Design verifiable Nutria decision logic for AI agent plans, release gates, approvals, retries, resource allocation and state transitions. Use when model output proposes an action that needs deterministic policy evaluation independent of side effects.
license: Apache-2.0
compatibility: Nutria regular CLI v0.58.0 or later; confirm installed APIs before use.
---

# Design a verifiable decision boundary

1. Identify the decision, the exact resource or revision, the trusted inputs, explicit authority, and the action the runner might take. Model output is a proposal, not proof of facts or permission. Reject empty or whitespace-only resource identifiers; compare nonblank approved identities exactly without normalizing them. The trusted caller supplies verified facts and approval flags; guest code cannot mint authority by asserting them.
2. Start with a pure function taking explicitly contracted records or enums. Return a Result: success contains the proposed decision or action data, failure has a stable machine-readable code and explanatory message. Keep ordinary domain rejection separate from fatal diagnostics such as denied capabilities and exhausted budgets.
3. Make the allowed transitions readable. Match enums and finite combinations explicitly; guard exceptions before broader cases. Preserve state on rejection. Use integers for bounded counts, check arithmetic limits and make terminal states absorb or reject late events. Avoid live time, network, filesystem access and randomness inside the decision; pass required facts as explicit inputs.
4. Write independent assertions over every finite state/event/approval combination, including missing evidence, stale approval, repeated requests and rejected transitions. Check the next state and all proposed effects. Partition products larger than 256 into disjoint bounded tests; do not claim exhaustive coverage of an unbounded domain.
5. Run version/capability discovery and verification. Inspect the named policy function, not only Main: effects of reporting and I/O at the boundary are not necessarily effects of the decision. Treat unknown effects as incomplete; purity is not a proof of correctness or authorization.

```sh
nutria --version
nutria doc --format=json result.Failure
nutria check --tests main.nutria
nutria test --diagnostic-format=json main.nutria
nutria inspect --format=json main.nutria
```

Use the exact replay command emitted by a failed property test. Retain the input facts and policy version in trusted host storage when a decision must be reproduced. Test replay is not a general execution-replay facility.

6. Keep evaluation and execution separate. After a successful decision, validate the proposed operation against current trusted facts (including the exact revision or resource), host approval, idempotency and quotas. A Result, prior approval for another target, or an effect report never authorizes a provider call. Do not silently retry a write after a fatal run error.

## Runnable example

The [release policy](assets/release/main.nutria) accepts trusted, explicit inputs, proposes a publish action without actually publishing anything, and tests 24 combinations of severity, evidence, approval and revision identity. It rejects stale approval and blank identities, and never normalizes one revision into another.

```sh
nutria fmt assets/release/main.nutria
nutria check --tests assets/release/main.nutria
nutria test assets/release/main.nutria
nutria inspect --format=json assets/release/main.nutria
nutria assets/release/main.nutria
```

Expect `Publish revision-42`. This is a proposed action, not a completed release. See the pinned [testing guide](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/testing.md) and [effects guide](https://github.com/nutria-lang/nutriac/blob/v0.58.0/docs/language/effects.md) for the baseline contracts.
