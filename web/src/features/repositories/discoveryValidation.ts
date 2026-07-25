export function validateRelativeDiscoveryPath(value: string): string | null {
  const path = value.trim();
  if (!path) return "Enter a path relative to the selected root.";
  if (path === ".") return "Choose a path below the configured root.";
  if (path.startsWith("/") || /^[a-zA-Z]:[\\/]/.test(path)) {
    return "Use a relative path, not an absolute filesystem path.";
  }
  if (path.includes("\\")) return "Use forward slashes between path segments.";
  if (path.includes("\0")) return "The path contains an invalid character.";
  if (path.split("/").some((segment) => segment === "..")) {
    return "Parent-directory traversal is not allowed.";
  }
  return null;
}

export function validateExclusionReason(value: string): string | null {
  const reason = value.trim();
  if (!reason) return "Explain why this path should be skipped.";
  if (reason.length > 500) return "Keep the reason to 500 characters or fewer.";
  return null;
}
