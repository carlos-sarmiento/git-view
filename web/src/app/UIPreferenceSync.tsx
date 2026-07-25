import { useEffect, useRef, useState } from "react";
import { api } from "../api/client";
import { normalizeUIPreferences } from "./preferences";
import { syncedPreferencesFromState, useUIStore } from "./store";

const saveDebounceMs = 500;

export function UIPreferenceSync() {
  const [ready, setReady] = useState(false);
  const seedServer = useRef(false);

  useEffect(() => {
    let active = true;
    void api
      .uiPreferences()
      .then((record) => {
        if (!active) return;
        if (record) {
          const current = syncedPreferencesFromState(useUIStore.getState());
          useUIStore
            .getState()
            .applySyncedPreferences(normalizeUIPreferences(record.value, current));
        } else {
          seedServer.current = true;
        }
        setReady(true);
      })
      .catch(() => {
        if (active) setReady(true);
      });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    if (!ready) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let previous = JSON.stringify(syncedPreferencesFromState(useUIStore.getState()));
    const scheduleSave = (value: ReturnType<typeof syncedPreferencesFromState>) => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        void api.saveUIPreferences(value).catch(() => undefined);
      }, saveDebounceMs);
    };

    if (seedServer.current) {
      seedServer.current = false;
      scheduleSave(syncedPreferencesFromState(useUIStore.getState()));
    }

    const unsubscribe = useUIStore.subscribe((state) => {
      const value = syncedPreferencesFromState(state);
      const serialized = JSON.stringify(value);
      if (serialized === previous) return;
      previous = serialized;
      scheduleSave(value);
    });
    return () => {
      clearTimeout(timer);
      unsubscribe();
    };
  }, [ready]);

  return null;
}
