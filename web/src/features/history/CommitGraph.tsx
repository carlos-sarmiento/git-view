import type { CommitSummary } from "../../api/types";

const laneColors = [
  "var(--graph-cyan)",
  "var(--graph-magenta)",
  "var(--graph-gold)",
  "var(--graph-blue)",
];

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
