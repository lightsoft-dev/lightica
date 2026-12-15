/**
 * Lightsoft fork (LIGH-1482): the home and lock screen widget opens
 * `<bundle id>://new-task` (`native/LighticaWidget.swift`). The widget runs in
 * its own process and cannot read the app's Keychain, so the link carries no
 * workspace. `app/+native-intent.ts` sends it here, and it becomes the link the
 * "Add Task" shortcut opens: the new-issue screen of the workspace the app last
 * had open, started from the quick-add defaults.
 */
import { useWorkspaceStore } from "@/data/workspace-store";
import { QUICK_ADD_PARAM } from "../quick-add/draft-preset";

export const NEW_TASK_LINK_PATH = "new-task";

/** True for the widget's link, with or without a scheme. */
export function isNewTaskLink(url: string): boolean {
  const rest = url.replace(/^[a-z][a-z0-9+.-]*:\/\//i, "");
  const route = rest.split(/[?#]/, 1)[0] ?? "";
  return route.replace(/^\/+|\/+$/g, "") === NEW_TASK_LINK_PATH;
}

/**
 * Where the widget's link lands. Without a workspace (signed out, or none
 * picked yet) the app opens at its entry route, which sends the user to sign
 * in or pick a workspace.
 */
export function newTaskRoute(slug: string | null): string {
  if (!slug) return "/";
  return `/${encodeURIComponent(slug)}/new-issue?${QUICK_ADD_PARAM}=1`;
}

/**
 * Expo Router's link hook. On a cold start the workspace store is still empty,
 * so the slug comes from SecureStore, the same read the auth bootstrap does.
 * Every other link passes through unchanged.
 */
export async function redirectSystemPath({ path }: { path: string; initial: boolean }) {
  if (!isNewTaskLink(path)) return path;
  try {
    const store = useWorkspaceStore.getState();
    return newTaskRoute(store.currentWorkspaceSlug ?? (await store.restoreSlug()));
  } catch {
    return newTaskRoute(null);
  }
}
