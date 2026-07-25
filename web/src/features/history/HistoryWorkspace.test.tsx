import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderWithClient } from "../../test/render";
import { HistoryWorkspace } from "./HistoryWorkspace";

describe("HistoryWorkspace", () => {
  it("loads commit details, changed paths, and a real file diff from API hooks", async () => {
    renderWithClient(<HistoryWorkspace repositoryId="gitviewer" />);

    expect(await screen.findByText("Changed files")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /web\/src\/app\/App\.tsx/ })).toBeInTheDocument();
    expect(await screen.findByLabelText("Commit diff for web/src/app/App.tsx")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "All commits loaded" })).toBeDisabled();
  });
});
