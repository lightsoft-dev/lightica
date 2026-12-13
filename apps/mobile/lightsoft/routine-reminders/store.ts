/**
 * Persisted routine list (client-owned preference, so Zustand). Every change
 * is written to the Keychain and then re-applied to the scheduled
 * notifications; see `config.ts`.
 */
import { create } from "zustand";
import * as SecureStore from "expo-secure-store";
import {
  ROUTINE_STORAGE_KEY,
  parseRoutines,
  removeRoutine,
  serializeRoutines,
  upsertRoutine,
  type Routine,
} from "./config";
import { readReminderPermission, syncRoutineNotifications } from "./scheduler";

interface RoutineState {
  /** null until the stored list has been read. */
  routines: Routine[] | null;
  load: () => Promise<Routine[]>;
  /**
   * Re-schedules the notifications from the current list, once notifications
   * are allowed (until then the list is only stored). Runs are queued and each
   * reads the list when it starts, so overlapping changes never leave a stale
   * schedule behind.
   */
  apply: () => Promise<void>;
  save: (routine: Routine) => Promise<void>;
  remove: (id: string) => Promise<void>;
  setEnabled: (id: string, enabled: boolean) => Promise<void>;
}

let loading: Promise<Routine[]> | null = null;
let applying: Promise<void> = Promise.resolve();

export const useRoutineStore = create<RoutineState>((set, get) => {
  const commit = async (next: Routine[]) => {
    set({ routines: next });
    await SecureStore.setItemAsync(ROUTINE_STORAGE_KEY, serializeRoutines(next));
    await get().apply();
  };

  return {
    routines: null,

    load: () => {
      const current = get().routines;
      if (current) return Promise.resolve(current);
      loading ??= SecureStore.getItemAsync(ROUTINE_STORAGE_KEY).then((json) => {
        const routines = parseRoutines(json);
        set({ routines });
        return routines;
      });
      return loading;
    },

    apply: () => {
      const run = applying.then(async () => {
        const routines = await get().load();
        if ((await readReminderPermission()) !== "granted") return;
        await syncRoutineNotifications(get().routines ?? routines);
      });
      applying = run.catch(() => undefined);
      return run;
    },

    save: async (routine) => commit(upsertRoutine(await get().load(), routine)),

    remove: async (id) => commit(removeRoutine(await get().load(), id)),

    setEnabled: async (id, enabled) => {
      const routines = await get().load();
      const routine = routines.find((r) => r.id === id);
      if (!routine || routine.enabled === enabled) return;
      await commit(upsertRoutine(routines, { ...routine, enabled }));
    },
  };
});
