import { render, screen } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { App } from "./App";
import { useUIStore } from "./store";

const state = vi.hoisted(() => ({
  repositories: undefined as { id: string }[] | undefined,
  workspace: vi.fn(),
}));

vi.mock("../api/queries", () => ({
  useRealtimeInvalidation: () => {},
  useRepositories: () => ({ data: state.repositories }),
}));
vi.mock("../features/repositories/RepositoryWorkspace", () => ({
  RepositoryWorkspace: () => {
    state.workspace();
    return <div>Workspace</div>;
  },
}));
vi.mock("../features/repositories/Dashboard", () => ({
  Dashboard: () => <div>Dashboard</div>,
}));
vi.mock("../features/repositories/RepositoryRail", () => ({ RepositoryRail: () => null }));
vi.mock("../features/operations/OperationDrawer", () => ({ OperationDrawer: () => null }));
vi.mock("../features/operations/OperationFailureToasts", () => ({
  OperationFailureToasts: () => null,
}));
vi.mock("./UIPreferenceSync", () => ({ UIPreferenceSync: () => null }));

beforeEach(() => {
  state.repositories = undefined;
  state.workspace.mockClear();
  useUIStore.setState({ selectedRepositoryId: "selected" });
});

it("does not mount a persisted workspace before validating its repository", () => {
  const view = render(<App />);
  expect(state.workspace).not.toHaveBeenCalled();
  state.repositories = [];
  view.rerender(<App />);
  expect(state.workspace).not.toHaveBeenCalled();
  expect(useUIStore.getState().selectedRepositoryId).toBeNull();
  expect(screen.getByText("Dashboard")).toBeInTheDocument();
});

it("closes an open workspace when a refreshed list no longer contains it", () => {
  state.repositories = [{ id: "selected" }];
  const view = render(<App />);
  expect(screen.getByText("Workspace")).toBeInTheDocument();
  state.workspace.mockClear();
  state.repositories = [];
  view.rerender(<App />);
  expect(state.workspace).not.toHaveBeenCalled();
  expect(screen.queryByText("Workspace")).not.toBeInTheDocument();
  expect(useUIStore.getState().selectedRepositoryId).toBeNull();
});
