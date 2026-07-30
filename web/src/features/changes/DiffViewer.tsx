import {
  ArrowDown,
  ArrowUp,
  Columns2,
  Copy,
  FileDiff as FileDiffIcon,
  Rows3,
  WrapText,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { CSSProperties, MutableRefObject } from "react";
import { useDiff, useRepositoryStatus } from "../../api/queries";
import type { FileDiff } from "../../api/types";
import { useUIStore } from "../../app/store";
import {
  ButtonSpinner,
  ContentLoadingState,
  EmptyState,
  IconButton,
  SegmentedControl,
  cx,
} from "../../design-system/primitives";
import {
  buildSplitRows,
  combinedDiffParentCount,
  hasCombinedDiff,
  splitCombinedDiffLine,
  visibleDiffPatch,
} from "./diffLayout";

function SplitDiff({
  diff,
  hunkRefs,
}: {
  diff: FileDiff;
  hunkRefs: MutableRefObject<Array<HTMLElement | null>>;
}) {
  const oldLabel = diff.baseline === "staged" ? "HEAD" : "INDEX";
  const newLabel = diff.baseline === "staged" ? "INDEX" : "WORKING TREE";
  const lines = diff.hunks.flatMap((hunk) => hunk.lines);
  const singleSidedKind =
    lines.length > 0 && lines.every((line) => line.kind === "addition")
      ? "addition"
      : lines.length > 0 && lines.every((line) => line.kind === "deletion")
        ? "deletion"
        : null;
  const singleSidedLabel = singleSidedKind === "addition" ? newLabel : oldLabel;

  return (
    <div
      className={cx("split-diff", singleSidedKind && "is-single-sided")}
      role="table"
      aria-label={singleSidedKind ? "Single-sided file diff" : "Side-by-side file diff"}
    >
      <div className="split-diff__heading">
        {singleSidedKind ? (
          <span>{singleSidedLabel}</span>
        ) : (
          <>
            <span>{oldLabel}</span>
            <span>{newLabel}</span>
          </>
        )}
      </div>
      {diff.hunks.map((hunk, hunkIndex) => (
        <section
          className="split-diff__hunk"
          key={hunk.id}
          ref={(element) => {
            hunkRefs.current[hunkIndex] = element;
          }}
        >
          <h3>{hunk.header}</h3>
          {singleSidedKind
            ? hunk.lines.map((line, index) => (
                <div
                  className="split-diff__row is-single-sided"
                  role="row"
                  key={`${hunk.id}-${index}`}
                >
                  <span className="diff-line-number">
                    {singleSidedKind === "addition" ? line.newNumber : line.oldNumber}
                  </span>
                  <code className={`diff-cell--${singleSidedKind}`}>{line.content}</code>
                </div>
              ))
            : buildSplitRows(hunk.lines).map((row, index) => (
                <div className="split-diff__row" role="row" key={`${hunk.id}-${index}`}>
                  <span className="diff-line-number">{row.oldLine?.oldNumber ?? ""}</span>
                  <code
                    className={cx(
                      row.oldLine?.kind === "deletion" && "diff-cell--deletion",
                      !row.oldLine && "diff-cell--empty",
                    )}
                  >
                    {row.oldLine?.content ?? ""}
                  </code>
                  <span className="diff-line-number">{row.newLine?.newNumber ?? ""}</span>
                  <code
                    className={cx(
                      row.newLine?.kind === "addition" && "diff-cell--addition",
                      !row.newLine && "diff-cell--empty",
                    )}
                  >
                    {row.newLine?.content ?? ""}
                  </code>
                </div>
              ))}
        </section>
      ))}
    </div>
  );
}

function CombinedDiff({
  diff,
  hunkRefs,
}: {
  diff: FileDiff;
  hunkRefs: MutableRefObject<Array<HTMLElement | null>>;
}) {
  return (
    <div className="combined-diff" role="table" aria-label="Combined conflict diff">
      {diff.hunks.map((hunk, hunkIndex) => {
        const parentCount = combinedDiffParentCount(hunk.header);
        if (!parentCount) return null;
        const gridStyle = {
          "--combined-columns": parentCount,
        } as CSSProperties;
        return (
          <section
            className="combined-diff__hunk"
            key={hunk.id}
            ref={(element) => {
              hunkRefs.current[hunkIndex] = element;
            }}
          >
            <h3>{hunk.header}</h3>
            <div className="combined-diff__heading" style={gridStyle}>
              {Array.from({ length: parentCount }, (_, index) => (
                <span key={index}>P{index + 1}</span>
              ))}
              <span>Combined result</span>
            </div>
            {hunk.lines.map((line, lineIndex) => {
              const combined = splitCombinedDiffLine(line, parentCount);
              return (
                <div
                  className={cx("combined-diff__line", `is-${line.kind}`)}
                  style={gridStyle}
                  role="row"
                  key={`${hunk.id}-${lineIndex}`}
                >
                  {combined.markers.map((marker, markerIndex) => (
                    <span
                      className={cx(
                        "combined-diff__marker",
                        marker === "+" && "is-addition",
                        marker === "-" && "is-deletion",
                      )}
                      aria-label={`Parent ${markerIndex + 1}: ${
                        marker === "+" ? "added" : marker === "-" ? "removed" : "unchanged"
                      }`}
                      key={markerIndex}
                    >
                      {marker === " " ? "·" : marker}
                    </span>
                  ))}
                  {combined.markers.length === 0 &&
                    Array.from({ length: parentCount }, (_, index) => (
                      <span className="combined-diff__marker" key={index}>
                        ·
                      </span>
                    ))}
                  <code>{combined.content}</code>
                </div>
              );
            })}
          </section>
        );
      })}
    </div>
  );
}

export function DiffViewer({ repositoryId }: { repositoryId: string }) {
  const { selectedPath, selectedBaseline, diffMode, setDiffMode, lineWrapping, setLineWrapping } =
    useUIStore();
  const [activeHunk, setActiveHunk] = useState(0);
  const [expanded, setExpanded] = useState(false);
  const hunkRefs = useRef<Array<HTMLElement | null>>([]);
  const {
    data: queriedDiff,
    isLoading,
    isFetching,
    error,
  } = useDiff(repositoryId, selectedPath, selectedBaseline, expanded);
  const { data: status } = useRepositoryStatus(repositoryId);
  const diff = queriedDiff?.path === selectedPath ? queriedDiff : undefined;
  const selectedChange = status?.files.find((file) => file.path === selectedPath);
  const combined = diff ? hasCombinedDiff(diff) : false;

  useEffect(() => {
    setActiveHunk(0);
    setExpanded(false);
    hunkRefs.current = [];
  }, [selectedPath, selectedBaseline]);

  const goToHunk = (index: number) => {
    if (!diff || index < 0 || index >= diff.hunks.length) return;
    setActiveHunk(index);
    hunkRefs.current[index]?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  if (!selectedPath)
    return (
      <EmptyState
        icon={Columns2}
        title="Select a changed file"
        detail="Staged files compare HEAD to the index. Unstaged files compare the index to your working tree."
      />
    );
  if ((isLoading || isFetching) && !diff)
    return (
      <ContentLoadingState
        className="diff-loading-state"
        label="Loading file diff"
        detail={selectedPath}
      />
    );
  if (error || !diff)
    return (
      <EmptyState
        icon={FileDiffIcon}
        title="Diff could not be loaded"
        detail="Choose another changed file or retry after refreshing repository state."
      />
    );
  if (diff.binary)
    return (
      <EmptyState
        icon={Columns2}
        title="Binary file changed"
        detail="Text rendering is disabled for binary content. File metadata remains available in the change panel."
      />
    );

  return (
    <section className="diff-viewer" aria-label={`Diff for ${selectedPath}`}>
      <header className="diff-toolbar">
        <div className="diff-toolbar__path">
          <span className={cx("baseline-chip", `is-${selectedBaseline}`)}>
            {selectedBaseline === "staged" ? "INDEX" : "WORKTREE"}
          </span>
          <strong>{selectedPath}</strong>
          {isFetching && <span className="refreshing">refreshing</span>}
          {diff.hunks.length > 0 && (
            <span className="hunk-position">
              hunk {Math.min(activeHunk + 1, diff.hunks.length)} / {diff.hunks.length}
            </span>
          )}
        </div>
        <div className="diff-toolbar__actions">
          <IconButton
            icon={ArrowUp}
            label="Previous diff hunk"
            disabled={activeHunk <= 0}
            onClick={() => goToHunk(activeHunk - 1)}
          />
          <IconButton
            icon={ArrowDown}
            label="Next diff hunk"
            disabled={activeHunk >= diff.hunks.length - 1}
            onClick={() => goToHunk(activeHunk + 1)}
          />
          <IconButton
            icon={WrapText}
            label={lineWrapping ? "Disable line wrapping" : "Enable line wrapping"}
            active={lineWrapping}
            aria-pressed={lineWrapping}
            onClick={() => setLineWrapping(!lineWrapping)}
          />
          <SegmentedControl
            value={diffMode}
            onChange={setDiffMode}
            label="Diff layout"
            options={[
              { value: "split", label: "Split", icon: Columns2 },
              { value: "inline", label: "Inline", icon: Rows3 },
            ]}
          />
        </div>
      </header>
      {diff.truncated && (
        <div className="limit-banner" role="status">
          <span>
            {expanded && isFetching
              ? "Loading the expanded server-bounded diff…"
              : expanded
                ? "This diff reached the expanded server safety limit. The visible patch is the largest review available in the browser."
                : "This large diff is showing the initial bounded review. Load a larger server-bounded response when needed."}
          </span>
          <div className="limit-banner__actions">
            {(!expanded || (expanded && isFetching)) && (
              <button
                type="button"
                aria-busy={(expanded && isFetching) || undefined}
                disabled={expanded && isFetching}
                onClick={() => setExpanded(true)}
              >
                {expanded && isFetching && <ButtonSpinner size={12} />}
                {expanded && isFetching ? "Loading more…" : "Load more"}
              </button>
            )}
            <button
              type="button"
              onClick={() => void navigator.clipboard?.writeText(visibleDiffPatch(diff))}
            >
              <Copy size={12} /> Copy visible diff
            </button>
          </div>
        </div>
      )}
      <div className={cx("diff-content", lineWrapping && "is-wrapped")}>
        {diff.hunks.length === 0 ? (
          <EmptyState
            icon={FileDiffIcon}
            title={
              selectedChange?.status === "conflicted"
                ? "Conflict diff unavailable"
                : "No textual changes"
            }
            detail={
              selectedChange?.status === "conflicted"
                ? "Git reports this path as conflicted, but returned no combined conflict hunks for the selected baseline. Refresh after the index changes."
                : "Git returned no structured hunks for this file and baseline."
            }
          />
        ) : combined ? (
          <CombinedDiff diff={diff} hunkRefs={hunkRefs} />
        ) : diffMode === "split" ? (
          <SplitDiff diff={diff} hunkRefs={hunkRefs} />
        ) : (
          <div className="inline-diff" role="table" aria-label="Inline file diff">
            {diff.hunks.map((hunk, hunkIndex) => (
              <section
                className="diff-hunk"
                key={hunk.id}
                ref={(element) => {
                  hunkRefs.current[hunkIndex] = element;
                }}
              >
                <h3>{hunk.header}</h3>
                {hunk.lines.map((line, index) => (
                  <div
                    className={cx("inline-diff__line", `is-${line.kind}`)}
                    role="row"
                    key={`${line.oldNumber}-${line.newNumber}-${index}`}
                  >
                    <span>{line.oldNumber ?? ""}</span>
                    <span>{line.newNumber ?? ""}</span>
                    <code>
                      {line.kind === "addition" ? "+" : line.kind === "deletion" ? "−" : " "}
                      {line.content}
                    </code>
                  </div>
                ))}
              </section>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}
