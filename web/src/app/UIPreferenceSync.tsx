import { useEffect } from "react";
import { api } from "../api/client";
import { normalizeUIPreferences } from "./preferences";
import { syncedPreferencesFromState, useUIStore } from "./store";

const saveDebounceMs = 500;

export function UIPreferenceSync() {
  useEffect(() => {
    let active = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let hydrating = true;
    let localChanged = false;
    let applyingServerValue = false;
    let previous = JSON.stringify(syncedPreferencesFromState(useUIStore.getState()));
    const scheduleSave = (value: ReturnType<typeof syncedPreferencesFromState>) => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        void api.saveUIPreferences(value).catch(() => undefined);
      }, saveDebounceMs);
    };

    const unsubscribe = useUIStore.subscribe((state) => {
      const value = syncedPreferencesFromState(state);
      const serialized = JSON.stringify(value);
      if (serialized === previous) return;
      previous = serialized;
      if (applyingServerValue) return;
      if (hydrating) {
        localChanged = true;
        return;
      }
      scheduleSave(value);
    });

    void api
      .uiPreferences()
      .then((record) => {
        if (!active) return;
        hydrating = false;
        if (localChanged) {
          scheduleSave(syncedPreferencesFromState(useUIStore.getState()));
          return;
        }
        if (!record) {
          scheduleSave(syncedPreferencesFromState(useUIStore.getState()));
          return;
        }
        const current = syncedPreferencesFromState(useUIStore.getState());
        applyingServerValue = true;
        useUIStore.getState().applySyncedPreferences(normalizeUIPreferences(record.value, current));
        applyingServerValue = false;
        previous = JSON.stringify(syncedPreferencesFromState(useUIStore.getState()));
      })
      .catch(() => {
        if (!active) return;
        hydrating = false;
      });

    return () => {
      active = false;
      clearTimeout(timer);
      unsubscribe();
    };
  }, []);

  return null;
}
