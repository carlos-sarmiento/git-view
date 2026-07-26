import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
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
  it("compacts single-child directory chains and keeps files selectable", async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();
    render(<FileTree nodes={tree} selectedPath={null} onSelect={onSelect} />);

    expect(screen.getByText("web / src / app")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "App.tsx" }));
    expect(onSelect).toHaveBeenCalledWith("web/src/app/App.tsx");
  });
});
