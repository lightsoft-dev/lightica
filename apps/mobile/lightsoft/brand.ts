/**
 * Lightsoft fork: the Lightica build of the mobile app.
 *
 * The brand is opt-in through EXPO_PUBLIC_APP_BRAND=lightica (set by
 * `.env.lightica`, which the `*:lightica` scripts load). Without it the app is
 * upstream's Multica build, so upstream's config tests and brand sync keep
 * passing and a release merge never has to reconcile two brands in one file.
 * The same variable is read at prebuild time by `lightsoft/app-config.js`.
 */
export const IS_LIGHTICA = process.env.EXPO_PUBLIC_APP_BRAND === "lightica";

export const LIGHTICA_NAME = "Lightica";

/**
 * Returns `resources` with the product name swapped in every string. Upstream
 * copy names the product inline ("Sign in to Multica"), so this renames it
 * without forking the locale files.
 */
export function brandResources<T>(resources: T, enabled: boolean = IS_LIGHTICA): T {
  if (!enabled) return resources;
  const rename = (value: unknown): unknown => {
    if (typeof value === "string") return value.replaceAll("Multica", LIGHTICA_NAME);
    if (Array.isArray(value)) return value.map(rename);
    if (typeof value === "object" && value !== null) {
      return Object.fromEntries(
        Object.entries(value).map(([key, child]) => [key, rename(child)]),
      );
    }
    return value;
  };
  return rename(resources) as T;
}
