# ADR 0010 — The formula: Gate, Derive, Deliver, Verify, and an envelope om never crosses

- **Status:** accepted
- **Date:** 2026-12-12
- **Relates to:** ADR 0003 (simple network and identity), ADR 0004 (one origin per service)

## Context

Running one ordinary app through om took several fixes, each a gap between what the compose file said and what the
machine did: a secret with no value, a file the container user could not read, a password the app refused, a port the
app did not listen on. Each fix was small, but a list of cases never ends, and an app's own rules cannot be known by om.

## Decision

om is one formula applied to a declaration: **Gate → Derive → Deliver → Verify**.

- The **declaration** (compose files and labels) is the only source of facts. om never special-cases a product.
- The **gate** refuses only what breaks om's own boundary (`privileged`, `ports`, `om_*` names, the engine socket and om's
  own folders, plaintext secret files). Other dangerous settings need the user's yes, which is written into the file
  (`om.policy.allow`), tied to what was seen (`om.policy.seen`) and logged as a generation. A file cannot grant itself one.
- **Derive** works out what the declaration implies: pins, networks, routes, and each secret's value by one ladder,
  stored, else built from other secrets (`om.template`), else generated.
- **Deliver** hands each resource over in a generic form the app can use (a file readable in the container, a network, a
  route).
- **Verify** reads the engine's facts after delivery and explains a failure from them.
- om owns the **envelope** (isolation, routing, delivery, evidence) and never the app's inner state: a password changed
  inside an existing database, an app's own rules for passwords, how an image reads a variable. Past that line om reports
  the evidence and stops.

Two tests hold the formula: every command names its stage (`TestEveryCommandHasAStage`), and om's code names no product
outside an example or the catalog (`TestOmCodeNamesNoProduct`).

## Consequences

- A new command or feature must say which stage it is. One that fits none is not added.
- A new app that works with the formula needs no change in om. A failure that needs knowledge of the app is reported with
  its evidence, not fixed by a special case.
- Rotating a secret inside a running database, or reading a secret that an image takes only as a plain variable, stay
  outside om by design.
