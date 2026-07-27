import Editor, { loader } from "@monaco-editor/react";
import type { Environment } from "monaco-editor";
import "monaco-editor/esm/vs/basic-languages/css/css.contribution";
import "monaco-editor/esm/vs/basic-languages/go/go.contribution";
import "monaco-editor/esm/vs/basic-languages/html/html.contribution";
import "monaco-editor/esm/vs/basic-languages/javascript/javascript.contribution";
import "monaco-editor/esm/vs/basic-languages/markdown/markdown.contribution";
import "monaco-editor/esm/vs/basic-languages/typescript/typescript.contribution";
import "monaco-editor/esm/vs/basic-languages/yaml/yaml.contribution";
import * as monaco from "monaco-editor/esm/vs/editor/editor.api";
import EditorWorker from "monaco-editor/esm/vs/editor/editor.worker?worker";
import "monaco-editor/esm/vs/language/json/monaco.contribution";
import JsonWorker from "monaco-editor/esm/vs/language/json/json.worker?worker";
import type { FileContent } from "../../api/types";
import { Skeleton } from "../../design-system/primitives";

(globalThis as typeof globalThis & { MonacoEnvironment?: Environment }).MonacoEnvironment = {
  getWorker: (_workerId, label) => (label === "json" ? new JsonWorker() : new EditorWorker()),
};
loader.config({ monaco: monaco as typeof import("monaco-editor") });

function SourceSkeleton() {
  return (
    <div className="source-skeleton">
      <Skeleton />
      <Skeleton />
      <Skeleton />
    </div>
  );
}

export default function MonacoSourceEditor({
  file,
  theme,
}: {
  file: FileContent;
  theme: "light" | "dark";
}) {
  return (
    <Editor
      path={file.path}
      language={file.language}
      value={file.content}
      theme={theme === "dark" ? "vs-dark" : "light"}
      loading={<SourceSkeleton />}
      options={{
        readOnly: true,
        minimap: { enabled: true },
        fontFamily: "IBM Plex Mono",
        fontSize: 15.5,
        lineHeight: 24,
        renderLineHighlight: "line",
        scrollBeyondLastLine: false,
        smoothScrolling: true,
        automaticLayout: true,
        padding: { top: 14, bottom: 14 },
      }}
    />
  );
}
