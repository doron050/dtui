# ADR-0021: Render dashboard documents read-only in the terminal

**Status:** Accepted · **Date:** 2026-12-14

## Context

During an incident, an on-call operator connected through an SSH jump host
may need the team's saved service-health dashboard without leaving the
keyboard-driven investigation. A deep link requires a browser and breaks
that flow; `dtctl get dashboard` exposes the document as JSON, not as the
dashboard the team uses. Dashboard documents are user-authored assets with
their own layout, variables, and tile configuration, rather than curated
catalog views.

The choice of scope was informed by a scan of 163 dashboards on a
production-like tenant. Tile counts were:

| Tile kind | Count |
|---|---:|
| Markdown | 1,182 |
| Line charts | 957 |
| Single values | 920 |
| Tables | 520 |
| Bars | 385 |
| Donut / pie | 201 |

## Options considered

1. **Keep the status quo: list and deep-link.** This preserves the browser
   boundary but leaves the operator without the team's dashboard in the
   terminal workflow; `dtctl get dashboard` is JSON-only.
2. **Minimal v1: markdown, tables, single values, and a focused tile.** This
   would be smaller, but it would leave placeholders for most data tiles:
   line charts, single values, tables, and bars are among the most common
   measured kinds.
3. **Full terminal-grade coverage — chosen.** Render the common data
   visualization families in the terminal, prioritizing labels, values,
   trends, and useful comparisons over web-UI fidelity. Every data renderer
   retains a table fallback so incomplete settings or unknown visualizations
   remain inspectable.

## Decision

dtui renders dashboard documents as a bespoke, strictly read-only page. Data
tiles execute their generated DQL through the existing injected datasource
seam, with dashboard variables, tile timeframes, and effective filter
segments applied. JavaScript code tiles and code variables, Davis analyzers,
and prompt tiles are never executed; code variables use only their declared
default. Maps degrade to ranked tables, unknown visualizations fall back to
tables, and SLO tiles remain non-executing placeholders. The renderer is
terminal-grade, not presentation-grade: it favors useful labels, values, and
trends over web-UI fidelity.

The viewer cannot edit or save a dashboard. `o` hands off to the dashboard in
the web UI for full-fidelity rendering. This narrowly documents the bespoke
page as an exception to the catalog rule: a dashboard is a user-authored
document, not a curated `Spec`, like the problem and waterfall pages.

### Query budget

Dashboard queries are an explicitly bounded workload under
[ADR-0013](0013-query-budget.md), not a replacement for or supersession of its
budget:

- A tile is queried only when it intersects the viewport or the one-screen
  lookahead range.
- At most five tile queries are in flight.
- A new load or refresh generation cancels the previous generation; refresh
  and auto-refresh retain state and re-query only loaded tiles that are in
  range.
- A variable edit runs each affected query variable once and re-resolves only
  its dependents; unrelated variable and tile queries are not repeated.

### Document schema versions

The viewer's supported dashboard document schema is version **21**, the
version in the parser fixture and the live bench document
(`content.version`). `ParseDashboardDoc` remains tolerant: documents with
other versions are parsed best-effort rather than rejected, and the viewer
shows a visible notice that the schema is outside the supported version.
Per-tile versions such as `queryConfig.version` are independent of the
document version.

This decision supersedes the dashboard-tile-rendering clause in
[ADR-0014](0014-breadth-not-depth.md) and the corresponding vision and design
wording. It does not change the query-budget rule in ADR-0013 or the strictly
read-only constraint in [ADR-0011](0011-strictly-read-only.md).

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
