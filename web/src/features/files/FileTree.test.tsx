import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import type { TreeNode } from "../../api/types";
import { FileTree } from "./FileTree";

const tree: TreeNode[] = [
  {
    name: "web",
    path: "web",
    type: "directory",
    children: [
      {
        name: "src",
        path: "web/src",
        type: "directory",
        children: [
          {
            name: "app",
            path: "web/src/app",
            type: "directory",
            children: [{ name: "App.tsx", path: "web/src/app/App.tsx", type: "file" }],
          },
        ],
      },
    ],
  },
];

describe("FileTree", () => {
  it("renders each directory level and keeps files selectable", async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();
    function TreeHarness() {
      const [expandedPaths, setExpandedPaths] = useState(new Set(["web"]));
      return (
        <FileTree
          nodes={tree}
          selectedPath={null}
          onSelect={onSelect}
          expandedPaths={expandedPaths}
          onToggle={(path) =>
            setExpandedPaths((current) => {
              const next = new Set(current);
              if (next.has(path)) next.delete(path);
              else next.add(path);
              return next;
            })
          }
        />
      );
    }
    render(<TreeHarness />);

    expect(screen.getByRole("treeitem", { name: "web" })).toHaveAttribute("aria-level", "1");
    expect(screen.getByRole("treeitem", { name: "src" })).toHaveAttribute("aria-level", "2");
    await user.click(screen.getByRole("treeitem", { name: "src" }));
    await user.click(screen.getByRole("treeitem", { name: "app" }));
    await user.click(screen.getByRole("treeitem", { name: "App.tsx" }));
    expect(onSelect).toHaveBeenCalledWith("web/src/app/App.tsx");
  });

  it("shows the entire hierarchy while search expansion is active", () => {
    render(
      <FileTree
        nodes={tree}
        selectedPath={null}
        onSelect={vi.fn()}
        expandedPaths={new Set()}
        onToggle={vi.fn()}
        expandAll
      />,
    );

    expect(screen.getByRole("treeitem", { name: "App.tsx" })).toBeInTheDocument();
  });
});
