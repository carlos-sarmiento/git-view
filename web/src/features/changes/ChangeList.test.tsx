import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { mockStatus } from "../../api/mock";
import { useUIStore } from "../../app/store";
import { ChangeList } from "./ChangeList";

describe("ChangeList", () => {
  beforeEach(() => {
    useUIStore.setState({
      selectedPath: null,
      selectedBaseline: "unstaged",
      changeListMode: "tree",
    });
  });

  it("shows a mixed file in both staged and unstaged contexts", () => {
    render(<ChangeList files={mockStatus.files} onAction={() => {}} />);
    expect(screen.getAllByText("App.tsx")).toHaveLength(2);
    expect(screen.getByText("Staged changes")).toBeInTheDocument();
    expect(screen.getByText("Unstaged changes")).toBeInTheDocument();
  });

  it("selects the correct baseline and exposes a keyboard-labelled stage action", async () => {
    const onAction = vi.fn();
    const user = userEvent.setup();
    render(<ChangeList files={mockStatus.files} onAction={onAction} />);
    const stageButton = screen.getByRole("button", { name: "Stage internal/gitstate/status.go" });
    await user.click(stageButton);
    expect(onAction).toHaveBeenCalledWith("stage", "internal/gitstate/status.go", "files");
  });

  it("renders and collapses compacted directory chains in tree mode", async () => {
    const user = userEvent.setup();
    render(<ChangeList files={mockStatus.files} onAction={() => {}} />);
    expect(screen.getAllByRole("region", { name: "Folder web / src" })).toHaveLength(2);
    expect(screen.getAllByRole("region", { name: "Folder app" })).toHaveLength(2);

    await user.click(screen.getAllByTitle("Collapse app")[0]);
    expect(screen.getAllByText("App.tsx")).toHaveLength(1);

    await user.click(screen.getByRole("button", { name: "Flat" }));

    expect(screen.queryByRole("region", { name: "Folder web / src" })).not.toBeInTheDocument();
  });
});
