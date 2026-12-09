/**
 * Persisted quick-add defaults; see `config.ts` for the document and why it
 * lives in the Keychain. Client-owned preferences, so Zustand, not Query.
 */
import { create } from "zustand";
import * as SecureStore from "expo-secure-store";
import {
  FALLBACK_DEFAULTS,
  QUICK_ADD_STORAGE_KEY,
  parseQuickAddConfig,
  type QuickAddConfig,
  type QuickAddDefaults,
} from "./config";

const API_URL = process.env.EXPO_PUBLIC_API_URL ?? "";

// Shortcuts can run the action right after a restart, before the app itself has
// been opened; the default (when unlocked) would also do, this is just no
// stricter than the action needs. Nothing here is a credential.
const OPTIONS: SecureStore.SecureStoreOptions = {
  keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK,
};

interface QuickAddState {
  /** null until the stored document has been read. */
  config: QuickAddConfig | null;
  load: () => Promise<QuickAddConfig>;
  setDefaults: (slug: string, patch: Partial<QuickAddDefaults>) => Promise<void>;
}

let loading: Promise<QuickAddConfig> | null = null;

export const useQuickAddStore = create<QuickAddState>((set, get) => ({
  config: null,

  load: () => {
    const current = get().config;
    if (current) return Promise.resolve(current);
    loading ??= SecureStore.getItemAsync(QUICK_ADD_STORAGE_KEY, OPTIONS).then((json) => {
      const config = parseQuickAddConfig(json, API_URL);
      set({ config });
      // A build pointed at another server must not leave the action posting
      // to the previous one.
      const normalized = JSON.stringify(config);
      if (json && json !== normalized) {
        void SecureStore.setItemAsync(QUICK_ADD_STORAGE_KEY, normalized, OPTIONS);
      }
      return config;
    });
    return loading;
  },

  setDefaults: async (slug, patch) => {
    const config = await get().load();
    const next: QuickAddConfig = {
      ...config,
      workspaces: {
        ...config.workspaces,
        [slug]: { ...(config.workspaces[slug] ?? FALLBACK_DEFAULTS), ...patch },
      },
    };
    set({ config: next });
    await SecureStore.setItemAsync(QUICK_ADD_STORAGE_KEY, JSON.stringify(next), OPTIONS);
  },
}));

/** The defaults for a workspace, or null while loading or before seeding. */
export function useQuickAddDefaults(slug: string | null): QuickAddDefaults | null {
  return useQuickAddStore((s) => (slug ? (s.config?.workspaces[slug] ?? null) : null));
}
