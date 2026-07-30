import Editor, { loader } from "@monaco-editor/react";
import type { Environment } from "monaco-editor";
import { useEffect, useRef } from "react";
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
  const editorRef = useRef<monaco.editor.IStandaloneCodeEditor | null>(null);

  // @monaco-editor/react keeps a model per distinct `path` in Monaco's global
  // registry and only disposes the current one on unmount. Since this editor
  // stays mounted while `file.path` changes, browsing many files would leak a
  // model each. Dispose every model except the one the editor is showing.
  useEffect(() => {
    const editor = editorRef.current;
    if (!editor) return;
    const active = editor.getModel();
    for (const model of monaco.editor.getModels()) {
      if (model !== active) model.dispose();
    }
  }, [file.path]);

  return (
    <Editor
      path={file.path}
      onMount={(editor) => {
        editorRef.current = editor;
      }}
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
