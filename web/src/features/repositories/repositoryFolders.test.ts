import { describe, expect, it } from "vitest";
import { mockRepositories } from "../../api/mock";
import { organizeRepositories } from "./repositoryFilters";
import { repositoryFolders } from "./repositoryFolders";

describe("repository folders", () => {
  const base = mockRepositories[0];
  const dev = { ...base, id: "dev", path: ".", filesystemPath: "/dev" };
  const alpha = {
    ...base,
    id: "alpha",
    path: "experiments/alpha",
    filesystemPath: "/dev/experiments/alpha",
  };
  const beta = {
    ...base,
    id: "beta",
    path: "experiments/lab/beta",
    filesystemPath: "/dev/experiments/lab/beta",
  };
  const direct = { ...base, id: "direct", path: "direct", filesystemPath: "/dev/direct" };

  it("compacts single-child folders without crossing repository boundaries", () => {
    const repo = {
      ...alpha,
      path: ".tmp/e2e/root/alpha",
      filesystemPath: "/dev/.tmp/e2e/root/alpha",
    };
    const child = {
      ...beta,
      path: ".tmp/e2e/root/alpha/tools/test/beta",
      filesystemPath: "/dev/.tmp/e2e/root/alpha/tools/test/beta",
    };
    const tree = repositoryFolders(organizeRepositories([dev, repo, child], true));
    const folder = tree[0].children[0];
    expect(folder).toMatchObject({ name: ".tmp/e2e/root", path: "/dev/.tmp/e2e/root", count: 2 });
    expect(folder.children[0].entry?.repository.id).toBe("alpha");
    expect(folder.children[0].children[0]).toMatchObject({ name: "tools/test", count: 1 });
  });

  it("stops compacting at folder branches", () => {
    const repositories = ["root", "fixtures"].map((folder) => ({
      ...alpha,
      id: folder,
      path: `.tmp/e2e/${folder}/repo`,
      filesystemPath: `/dev/.tmp/e2e/${folder}/repo`,
    }));
    const tree = repositoryFolders(organizeRepositories([dev, ...repositories], true));
    expect(tree[0].children[0].name).toBe(".tmp/e2e");
    expect(tree[0].children[0].children.map((node) => node.name)).toEqual(["root", "fixtures"]);
  });

  it("groups separated siblings beneath shared intermediate folders", () => {
    const tree = repositoryFolders(organizeRepositories([dev, alpha, direct, beta], true));
    expect(tree).toHaveLength(1);
    const [experiments, repo] = tree[0].children;
    expect(experiments).toMatchObject({ name: "experiments", count: 2 });
    expect(experiments.children[0].entry?.repository.id).toBe("alpha");
    expect(experiments.children[1]).toMatchObject({ name: "lab", count: 1 });
    expect(experiments.children[1].children[0].entry?.repository.id).toBe("beta");
    expect(repo.entry?.repository.id).toBe("direct");
  });

  it("retains folders when the containing repository is filtered out", () => {
    const tree = repositoryFolders(organizeRepositories([alpha, beta], true, [dev, alpha, beta]));
    expect(tree).toHaveLength(1);
    expect(tree[0]).toMatchObject({ name: "experiments", count: 2 });
  });

  it("keeps an external worktree under its main repository, not a misleading folder", () => {
    const linked = {
      ...base,
      id: "linked",
      path: "worktrees/linked",
      filesystemPath: "/dev/worktrees/linked",
      worktree: { isLinked: true, mainRepositoryId: "alpha" },
    };
    const tree = repositoryFolders(organizeRepositories([dev, alpha, linked], true));
    const main = tree[0].children[0].children[0];
    expect(main.entry?.repository.id).toBe("alpha");
    expect(main.children[0].entry?.repository.id).toBe("linked");
    expect(tree[0].children[0].count).toBe(2);
  });
});
