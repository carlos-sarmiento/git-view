import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";
import { mockRepositories } from "../../api/mock";
import { organizeRepositories } from "./repositoryFilters";
import { RepositoryHierarchy } from "./RepositoryHierarchy";

it("collapses and expands folders without making them selectable repositories", async () => {
  const user = userEvent.setup();
  const repositories = ["alpha", "beta"].map((name) => ({
    ...mockRepositories[0],
    id: name,
    name,
    path: `experiments/lab/tests/${name}`,
  }));
  render(
    <RepositoryHierarchy
      entries={organizeRepositories(repositories, true)}
      renderRepository={({ repository, depth }) => (
        <button data-depth={depth}>{repository.name}</button>
      )}
    />,
  );
  expect(screen.getByRole("button", { name: "alpha" })).toHaveAttribute("data-depth", "1");
  await user.click(screen.getByRole("button", { name: "Collapse folder experiments/lab/tests" }));
  expect(screen.queryByRole("button", { name: "alpha" })).not.toBeInTheDocument();
  const folder = screen.getByRole("button", { name: "Expand folder experiments/lab/tests" });
  expect(folder).toHaveAttribute("aria-expanded", "false");
  await user.click(folder);
  expect(screen.getByRole("button", { name: "beta" })).toBeVisible();
});
