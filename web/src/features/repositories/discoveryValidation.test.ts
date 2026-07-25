import { describe, expect, it } from "vitest";
import { validateExclusionReason, validateRelativeDiscoveryPath } from "./discoveryValidation";

describe("discovery input validation", () => {
  it("accepts bounded root-relative paths", () => {
    expect(validateRelativeDiscoveryPath("teams/signal-yard")).toBeNull();
  });

  it("rejects absolute, traversal, and platform-ambiguous paths", () => {
    expect(validateRelativeDiscoveryPath("/srv/repos/app")).toMatch(/relative path/);
    expect(validateRelativeDiscoveryPath("teams/../private")).toMatch(/traversal/);
    expect(validateRelativeDiscoveryPath("teams\\app")).toMatch(/forward slashes/);
  });

  it("requires a concise exclusion reason", () => {
    expect(validateExclusionReason(" ")).toMatch(/Explain why/);
    expect(validateExclusionReason("Generated dependency cache")).toBeNull();
  });
});
