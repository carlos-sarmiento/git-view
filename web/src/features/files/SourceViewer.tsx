import { lazy, Suspense } from "react";
import { Skeleton } from "../../design-system/primitives";
import type { FileContent } from "../../api/types";

const MonacoSourceEditor = lazy(() => import("./MonacoSourceEditor"));

export function SourceViewer({ file, theme }: { file: FileContent; theme: "light" | "dark" }) {
  return (
    <Suspense
      fallback={
        <div className="source-skeleton">
          <Skeleton />
          <Skeleton />
          <Skeleton />
        </div>
      }
    >
      <MonacoSourceEditor file={file} theme={theme} />
    </Suspense>
  );
}
