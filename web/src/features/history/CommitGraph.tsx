import type { CommitSummary } from "../../api/types";

const laneColors = [
  "var(--graph-cyan)",
  "var(--graph-magenta)",
  "var(--graph-gold)",
  "var(--graph-blue)",
];

// DECORATIVE ONLY. This renders a per-row lane hint (the current commit's lane,
// a link to the previous row's lane, and a stub when the commit is a merge). It
// is deliberately NOT a faithful commit DAG: this component only sees the
// commit and its immediate predecessor, so it cannot draw pass-through edges
// for other lanes active at the row, and the merge stub's target lane is an
// approximation rather than a real parent→child edge. A correct graph would
// need a dedicated layout pass over the whole commit list (active-lane tracking
// and real parent SHA resolution). Until then the SVG stays `aria-hidden` so
// assistive tech is not given a misleading topology; the textual ref pills and
// commit metadata remain the authoritative representation.
export function CommitGraph({
  commit,
  previous,
}: {
  commit: CommitSummary;
  previous?: CommitSummary;
}) {
  const x = 14 + commit.lane * 16;
  const previousX = 14 + (previous?.lane ?? commit.lane) * 16;
  const color = laneColors[commit.lane % laneColors.length];
  return (
    <svg className="commit-graph" viewBox="0 0 72 50" aria-hidden="true" preserveAspectRatio="none">
      <path
        d={`M ${previousX} 0 C ${previousX} 18, ${x} 16, ${x} 25 L ${x} 50`}
        fill="none"
        stroke={color}
        strokeWidth="2"
      />
      {commit.parents.length > 1 && (
        <path
          d={`M ${x} 25 C ${x + 4} 34, ${x + 16} 34, ${x + 16} 50`}
          fill="none"
          stroke={laneColors[(commit.lane + 1) % laneColors.length]}
          strokeWidth="2"
        />
      )}
      <circle cx={x} cy="25" r="5" fill="var(--surface-1)" stroke={color} strokeWidth="2.5" />
      <circle cx={x} cy="25" r="1.8" fill={color} />
    </svg>
  );
}
