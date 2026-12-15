/**
 * Lightsoft fork additions to the Expo config, applied on top of upstream's
 * `app.config.ts` so that file keeps a three-line difference from upstream.
 *
 * - The quick-add config plugin (the Shortcuts action) is always applied.
 * - The Lightica identity (name, icon, bundle id) is applied only when
 *   EXPO_PUBLIC_APP_BRAND=lightica; see `lightsoft/brand.ts`. The launch
 *   screen is branded by `lightsoft/launch-screen-plugin.js`, and the "Add
 *   Task" widget (`lightsoft/widget/plugin.js`) is part of that build only.
 *
 * Plain CommonJS: Expo's config loader compiles `app.config.ts` itself but
 * not the TypeScript files it imports. Types are in `app-config.d.ts`.
 * Icons come from `lightsoft/desktop/make-icons.sh` at the repository root.
 */
const LIGHTICA_BUNDLE_ID = "dev.lightsoft.lightica.mobile";

/** @param {import("expo/config").ExpoConfig} config */
function withLightsoft(config) {
  const withQuickAdd = {
    ...config,
    plugins: [
      ...(config.plugins ?? []),
      "./lightsoft/quick-add/plugin.js",
      "./lightsoft/routine-reminders/plugin.js",
    ],
  };
  if (process.env.EXPO_PUBLIC_APP_BRAND !== "lightica") return withQuickAdd;

  const env = process.env.APP_ENV ?? "development";
  const variant =
    env === "production"
      ? { suffix: "", id: process.env.EXPO_BUNDLE_IDENTIFIER_PROD ?? LIGHTICA_BUNDLE_ID }
      : env === "staging"
        ? {
            suffix: " (Staging)",
            id: process.env.EXPO_BUNDLE_IDENTIFIER_STAGING ?? `${LIGHTICA_BUNDLE_ID}.staging`,
          }
        : {
            suffix: " (Dev)",
            id: process.env.EXPO_BUNDLE_IDENTIFIER_DEV ?? `${LIGHTICA_BUNDLE_ID}.dev`,
          };

  return {
    ...withQuickAdd,
    name: `Lightica${variant.suffix}`,
    slug: "lightica-mobile",
    icon: "./assets/lightica/icon.png",
    ios: { ...withQuickAdd.ios, bundleIdentifier: variant.id },
    plugins: [
      ...withQuickAdd.plugins,
      "./lightsoft/launch-screen-plugin.js",
      "./lightsoft/widget/plugin.js",
    ],
  };
}

module.exports = { withLightsoft };
