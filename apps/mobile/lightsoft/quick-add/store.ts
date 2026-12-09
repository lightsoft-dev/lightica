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
import { EDGE_ACCESS_HEADERS } from "../edge-access";

const API_URL = process.env.EXPO_PUBLIC_API_URL ?? "";

// Shortcuts can run the action right after a restart, before the app itself has
// been opened; the default (when unlocked) would also do, this is just no
// stricter than the action needs. The proxy headers, when the build has them,
// are the only credential here; the session token is stored separately.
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
      const config = parseQuickAddConfig(json, API_URL, { ...EDGE_ACCESS_HEADERS });
      set({ config });
      // Written on every change, including first launch: the action needs the
      // server URL and proxy headers even before any defaults are picked, and a
      // build pointed at another server must not leave it posting to the old one.
      const normalized = JSON.stringify(config);
      if (json !== normalized) {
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
