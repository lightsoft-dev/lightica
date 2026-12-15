/**
 * Lightsoft fork (LIGH-1222): keep the app free of the push entitlement.
 *
 * Installing expo-notifications makes prebuild add `aps-environment` to the
 * iOS entitlements. Routine reminders are local notifications and do not need
 * it, and the entitlement would make signing require the Push Notifications
 * capability (which personal teams cannot use). Remove this plugin if the app
 * ever registers for remote push.
 *
 * This plugin is listed among the app's own plugins, which prebuild registers
 * before the SDK's versioned plugins. Mods run last-registered first, so this
 * one sees the entitlements after expo-notifications has written them.
 */
const { withEntitlementsPlist } = require("expo/config-plugins");

/** @type {import("expo/config-plugins").ConfigPlugin} */
function withoutPushEntitlement(config) {
  return withEntitlementsPlist(config, (cfg) => {
    delete cfg.modResults["aps-environment"];
    return cfg;
  });
}

module.exports = withoutPushEntitlement;
