// @vitest-environment node
import { existsSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ConfigContext } from "expo/config";
import createConfig from "../app.config";

afterEach(() => vi.unstubAllEnvs());

function configFor(env: Record<string, string | undefined>) {
  for (const key of [
    "EXPO_BUNDLE_IDENTIFIER_DEV",
    "EXPO_BUNDLE_IDENTIFIER_STAGING",
    "EXPO_BUNDLE_IDENTIFIER_PROD",
    "EXPO_PUBLIC_APP_BRAND",
    "APP_ENV",
  ]) {
    vi.stubEnv(key, env[key]);
  }
  return createConfig({ config: {} } as ConfigContext);
}

describe("Lightsoft Expo config", () => {
  it("adds the quick-add plugin to the upstream build without renaming it", () => {
    const config = configFor({ APP_ENV: "production" });
    expect(config.name).toBe("Multica");
    expect(config.ios?.bundleIdentifier).toBe("ai.multica.mobile");
    expect(config.plugins).toContain("./lightsoft/quick-add/plugin.js");
    // The widget is a second bundle id to sign; upstream's build stays without it.
    expect(config.plugins).not.toContain("./lightsoft/widget/plugin.js");
  });

  it("adds the Add Task widget to the Lightica build", () => {
    const config = configFor({ APP_ENV: "production", EXPO_PUBLIC_APP_BRAND: "lightica" });
    expect(config.plugins).toContain("./lightsoft/widget/plugin.js");
  });

  it.each([
    ["production", "Lightica", "dev.lightsoft.lightica.mobile"],
    ["staging", "Lightica (Staging)", "dev.lightsoft.lightica.mobile.staging"],
    ["development", "Lightica (Dev)", "dev.lightsoft.lightica.mobile.dev"],
  ])("gives the Lightica %s build its own identity", (env, name, bundleIdentifier) => {
    const config = configFor({ APP_ENV: env, EXPO_PUBLIC_APP_BRAND: "lightica" });
    expect(config.name).toBe(name);
    expect(config.ios?.bundleIdentifier).toBe(bundleIdentifier);
    // Shared with upstream so existing multica:// links keep opening the app.
    expect(config.scheme).toBe("multica");
    expect(config.icon && existsSync(join(__dirname, "..", config.icon))).toBe(true);
  });

  it("keeps a signing override for the Lightica build", () => {
    const config = configFor({
      APP_ENV: "production",
      EXPO_PUBLIC_APP_BRAND: "lightica",
      EXPO_BUNDLE_IDENTIFIER_PROD: "com.example.lightica",
    });
    expect(config.ios?.bundleIdentifier).toBe("com.example.lightica");
  });
});
