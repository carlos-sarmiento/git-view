import { useEffect, useRef } from "react";
import type { ImperativePanelGroupHandle } from "react-resizable-panels";
import type { PaneLayoutKey } from "./preferences";
import { useUIStore } from "./store";

function layoutsEqual(left: number[], right: number[]) {
  return (
    left.length === right.length && left.every((size, index) => Math.abs(size - right[index]) < 0.1)
  );
}

export function useSyncedPanelLayout(key: PaneLayoutKey) {
  const groupRef = useRef<ImperativePanelGroupHandle>(null);
  const mounted = useRef(false);
  const layout = useUIStore((state) => state.paneLayouts[key]);
  const setPaneLayout = useUIStore((state) => state.setPaneLayout);

  useEffect(() => {
    if (!mounted.current) {
      mounted.current = true;
      return;
    }
    const current = groupRef.current?.getLayout();
    if (current && !layoutsEqual(current, layout)) groupRef.current?.setLayout(layout);
  }, [layout]);

  return {
    groupRef,
    layout,
    onLayout: (next: number[]) => {
      if (!layoutsEqual(layout, next)) setPaneLayout(key, next);
    },
  };
}
