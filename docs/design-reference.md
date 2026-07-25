# GitViewer visual reference

**Design direction:** Signal Yard — an industrial, high-density repository
control room with luminous state signals, quiet surfaces, and a WIP-first model.

**Reviewed:** 2026-07-25

## Reference evidence

The visual study used current official GitKraken material rather than archived
third-party screenshots:

- [Desktop interface guide](https://help.gitkraken.com/gitkraken-desktop/interface/),
  last updated May 2026. It documents the left panel, central commit graph,
  contextual commit panel, top action toolbar, persistent status bar, resizable
  sections, configurable graph columns, and WIP selection model.
- [Staging guide](https://help.gitkraken.com/gitkraken-desktop/staging/), including
  the 2025 WIP screenshot showing staged and unstaged groups beside the graph.
- [Diff guide](https://help.gitkraken.com/gitkraken-desktop/diff/), including the
  2025 full-screen diff screenshot showing a high-density source view, compact
  navigation controls, and a contextual changed-file panel.
- [Themes guide](https://help.gitkraken.com/gitkraken-desktop/themes/) for the
  expectation that both dark and light themes are first-class, not a simple
  color inversion.
- [GitKraken Desktop product page](https://www.gitkraken.com/git-client), updated
  July 2026, for the current product composition and visual-quality bar.

The managed browser service was unavailable in the implementation worker. The
official live pages and full-resolution screenshots were fetched directly and
inspected locally, preserving the substance of the required current-product
research.

GitKraken is the quality and interaction reference only. GitViewer does not use
its marks, artwork, exact palette, proprietary icons, or feature breadth.

## Principles carried into GitViewer

### Pane hierarchy

The interface has four persistent regions:

1. The repository rail owns global search, organization, filters, and switching.
2. The repository header owns identity, branch/upstream state, and common remote
   actions.
3. The primary workspace owns Changes, History, and Files without modal
   navigation.
4. The operation strip remains visible at the bottom and expands into durable
   progress and failure history.

Within Changes, the working-copy list, diff, and commit composer remain visible
as a resizable three-pane composition. History keeps the graph and details
adjacent. Files keeps the tree and read-only source view adjacent. Pane sizes are
stored by the resizable panel library under stable, repository-specific keys.

The contextual panel changes with the user's selection. It is never a generic
properties drawer and is not replaced by a sequence of blocking modals.

### Density and spacing

The shell uses a four-pixel base rhythm, with most controls 28–32 pixels high,
repository rows 43–67 pixels high, change rows 39 pixels high, and history rows
50 pixels high. One-pixel separators do more work than large card gutters.

Dense does not mean cramped: primary text, secondary path or upstream text, and
numeric status each have distinct alignment. Long paths and refs truncate at
the owning pane boundary. Hover reveals secondary actions without moving the
primary content.

Dashboard cards are an alternate view. The default remains a compact list that
can be scanned across hundreds of repositories.

### Typography

IBM Plex Sans Variable provides a technical but humane UI voice. IBM Plex Mono
is reserved for paths, refs, SHAs, counts, diff content, and machine-like status
labels.

The working scale is deliberately narrow:

- 8–10 px: metadata, column labels, paths, refs, and compact status.
- 11–13 px: controls and dense list content.
- 14–17 px: panel and contextual titles.
- 26–38 px: dashboard question and high-level metrics only.

Weight and alignment carry hierarchy before size. Uppercase is limited to short
eyebrows, baseline labels, and table headers.

### Original visual identity

Signal Yard replaces GitKraken's branded look with near-black mineral surfaces,
subtle teal signal light, squared three-pixel status labels, and a custom
three-node GitViewer mark. The defining visual is the thin luminous edge that
marks live or selected repository state, like a signal on a rail diagram.

The light theme uses warm-neutral paper surfaces and a deeper teal. It preserves
surface separation, semantic contrast, and the same information density rather
than merely inverting dark values.

## Semantic color system

- Teal means current, selected, staged baseline, live refresh, or an action that
  advances normal work.
- Green means clean, added, successful, or confirmed.
- Amber means dirty, modified, unstaged, or an action requiring attention but
  not yet blocked.
- Coral means conflict, deletion, interrupted state, failed operation, or
  destructive scope.
- Blue means remote, incoming, informational, or read-only context.
- Muted gray means inactive, unavailable, stale, or neutral metadata.

Color never acts alone. Every state also has text, a symbol, position, or shape:
status pills include labels, file badges contain letters, sync indicators include
arrows and counts, and operation rows name their terminal state.

## Branch and ref treatment

The current branch is always paired with repository identity and upstream. Ahead
and behind counts sit beside it rather than in a distant status bar. The branch
picker separates local and remote branch semantics, labels the current ref, and
never presents arbitrary Git arguments.

In history, refs are compact squared labels anchored to graph rows. Current refs
use the teal signal color, remote refs use blue, and neutral local refs use the
surface scale. Ref labels truncate before they displace commit messages.

## Graph behavior

WIP is a first-class row above commit history. It uses a dashed node to distinguish
mutable working state from immutable commits. Commit rows share a fixed 50-pixel
height so graph lanes, message, author, time, and SHA remain aligned.

The custom SVG renderer draws crisp two-pixel lanes, small outlined nodes, and a
limited set of stable colors. It is intentionally narrower than an all-refs
graph. No graph gesture mutates history, and there is no drag-and-drop branch
surgery.

History uses windowed rendering and a visible pagination boundary. Lane layout
must remain deterministic when older pages are appended.

## Toolbar and action grouping

Repository identity is on the left, branch and upstream are central, and remote
actions are grouped on the right. Fetch, Pull, Push or Publish, and Sync are
text-labeled at normal desktop sizes. Pull has a split menu for safe variants.
Refresh and rescan are separated from mutations by a divider.

Actions that are currently impossible remain disabled with an explanatory
label. High-frequency safe actions avoid confirmation. Discard, untracked
deletion, amend-pushed, abort, and future force actions require explicit scope.

## Feedback and state preservation

- Hover raises contrast and reveals local actions without shifting rows.
- Keyboard focus uses a two-ring teal outline visible in both themes.
- Predictable loading uses skeletons that preserve pane geometry.
- Live refresh uses a small signal dot and keeps selection and previous content
  while authoritative data refetches.
- Queued and running operations stay in the bottom strip and expose their phase.
- Success stays in operation history long enough to confirm what happened.
- Failure opens its readable summary and bounded Git stderr by default.
- Large or binary data produces a bounded explanation instead of a blank pane or
  blocking renderer.
- Empty states name the next useful action.

Motion is limited to short hover transitions, skeleton shimmer, and active
operation rotation. `prefers-reduced-motion` reduces all of them to effectively
instant state changes.

## Target compositions

At 1920×1080, the repository rail is 278 pixels, the full action labels remain
visible, and Changes defaults to approximately 25/49/26 percent across file
list, diff, and composer.

At 1440×900, the same hierarchy remains with narrower contextual panes. Long
paths truncate, while branch state and all primary Git actions remain visible.

At 1024×768, the rail narrows to 216 pixels, toolbar labels collapse to icons
where necessary, and each resizable pane enforces a usable minimum. The product
remains desktop-first; below 960 pixels it intentionally preserves a minimum
canvas instead of collapsing Git context into an ambiguous mobile stack.

## Quality gates

- Dark and light themes must both meet WCAG AA for normal text and critical
  status indicators.
- Every interactive element must be reachable with visible keyboard focus.
- Pane resizing, repository selection, workspace mode, diff mode, tree or flat
  mode, theme, and operation-drawer state must persist.
- Screenshots must be reviewed at 1024×768, 1440×900, and 1920×1080 after any
  shell-level layout change.
- The interface must remain recognizably Git-oriented even with all mock content
  removed.
- No GitKraken trademark, asset, proprietary icon, exact branded color system,
  or product-only feature is copied.
