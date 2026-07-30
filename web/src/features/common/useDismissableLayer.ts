import { useEffect } from "react";
import type { RefObject } from "react";

/**
 * Dismisses a transient layer (dropdown menu, popover) when the user clicks
 * outside the anchor or presses Escape. Mirrors the outside-click/Escape
 * handling already used by RepositoryRailFilters so toolbar menus behave
 * consistently. `anchorRef` must wrap both the trigger and the layer so a
 * click on the trigger is not treated as "outside".
 */
export function useDismissableLayer(
  active: boolean,
  onDismiss: () => void,
  anchorRef: RefObject<HTMLElement | null>,
) {
  useEffect(() => {
    if (!active) return;
    const onPointerDown = (event: MouseEvent) => {
      if (!anchorRef.current?.contains(event.target as Node)) onDismiss();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onDismiss();
    };
    document.addEventListener("mousedown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [active, onDismiss, anchorRef]);
}
