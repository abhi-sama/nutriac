# ADR 0046: Generate native API descriptors for agent discovery

Status: Proposed (local representative experiment; issue #117)

## Context

Version 0.54.0 has schema-v1 lookup, exact argument metadata, and conservative
preflight. Agents still interpret display signatures and prose for return
shapes, failures and grants. Keeping a second manual catalog risks drift.
At the time of this pilot, regular and accelerated release caps were 7.5% and 9%.

## Decision

- One structured declaration source generates the legacy compact doc/checker
  rows, a tagged JSONPath extension and a separate source catalog. Registered
  exports, effect inspection and actual runtime validation retain authority.
- Enrich five representative exports only. Keep schema version 1 and old
  fields; optional pre-encoded JSON contract metadata is emitted through
  doc lookup, not decoded by the evaluator. Unknown shapes require reasons;
  an absent contract is not an assertion of safety.
- Correlate return shapes with existing argument alternatives by index; a
  single return applies to all alternatives. Separate recoverable codes,
  completeness and known fatal categories/codes. Universal fatal conditions
  apply independently; callbacks can have unknown capability requirements.
- Expose resource selectors, not live grants, and conditional build presence.
  Installed registration is authoritative; the all-build source catalog has
  no installed flag and is explicitly incomplete. No language syntax,
  generic contracts, type inference or permission changes.
- Generator validates shapes and rule encodings; CI checks stale outputs.
  Runtime and CLI tests cover both legacy field projection and pilot semantics.
  Measure default/accelerated release gates, discovery, check and execution
  before extending enrichment to the other exports. LSP/embedded catalog
  consumers and #120 precise failure analysis are follow-ups.

## Alternatives

A second independent JSON registry duplicates arity and descriptions. A
runtime schema parser adds cold work and size. Generating only the offline
catalog would avoid runtime size but require a consumer to reconcile its
version/build with the installed registry. A full descriptor migration before
benchmarking would obscure the size cost and multiply the review surface.

The prototype stores pre-encoded JSON on the same row as the legacy compact
rule, avoiding a second discovery lookup. Kind-label data is generated
from the same source; ordinary evaluation does not inspect it.
