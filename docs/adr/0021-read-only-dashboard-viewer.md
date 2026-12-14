# ADR-0021: Render dashboard documents read-only in the terminal

**Status:** Accepted · **Date:** 2026-07-14

## Context

Dashboards are user-authored documents rather than curated catalog views.
Listing and deep-linking them alone breaks a useful terminal workflow:
operators often need a quick read of a saved dashboard while investigating.
The catalog remains the right home for reusable, curated entity and signal
queries, but dashboard documents have their own layout, variables, and tile
configuration.

## Decision

dtui renders dashboard documents as a bespoke, strictly read-only page.
Data tiles execute their generated DQL through the existing injected
datasource seam, with dashboard variables, tile timeframes, and effective
filter segments applied. JavaScript code tiles and code variables, Davis
analyzers, and prompt tiles are never executed; code variables use only their
declared default. Maps degrade to ranked tables, unknown visualizations fall
back to tables, and SLO tiles remain non-executing placeholders. The renderer
is terminal-grade, not presentation-grade: it favors useful labels, values,
and trends over web-UI fidelity.

The viewer cannot edit or save a dashboard. `o` hands off to the dashboard in
the web UI for full-fidelity rendering. This narrowly documents the bespoke
page as an exception to the catalog rule: a dashboard is a user-authored
document, not a curated `Spec`, like the problem and waterfall pages.

This decision supersedes the dashboard-tile-rendering clause in
[ADR-0014](0014-breadth-not-depth.md), the dashboard anti-goal in
[vision.md](../design/vision.md), and the corresponding anti-goal in
[tui.md](../design/tui.md). It does not change the strictly read-only
constraint in [ADR-0011](0011-strictly-read-only.md).

## Consequences

- The dashboard document parser and renderer live in the TUI layer; the
  catalog remains free of TUI dependencies.
- DQL tiles use ordinary read-only queries and the existing executor/source
  seam; API access remains outside `internal/tui`.
- Incomplete or unsupported web-dashboard features degrade visibly rather
  than executing code, mutating a document, or claiming visual equivalence.
- Future dashboard support should expand terminal-grade readability and
  synthetic regression coverage, not add editing or a second dashboard
  authoring surface.
