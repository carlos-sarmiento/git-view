import { lazy, Suspense } from "react";
import type { FileContent } from "../../api/types";
import { Skeleton } from "../../design-system/primitives";

const MonacoEditor = lazy(() => import("@monaco-editor/react"));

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
      <MonacoEditor
        path={file.path}
        language={file.language}
        value={file.content}
        theme={theme === "dark" ? "vs-dark" : "light"}
        options={{
          readOnly: true,
          minimap: { enabled: true },
          fontFamily: "IBM Plex Mono",
          fontSize: 12.5,
          lineHeight: 20,
          renderLineHighlight: "line",
          scrollBeyondLastLine: false,
          smoothScrolling: true,
          automaticLayout: true,
          padding: { top: 14, bottom: 14 },
        }}
      />
    </Suspense>
  );
}
