// @vitest-environment node
import { createRequire } from "node:module";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ExpoConfig, ConfigContext } from "expo/config";
import createConfig from "../../app.config";

const require = createRequire(import.meta.url);
const withoutPushEntitlement = require("./plugin.js") as (config: ExpoConfig) => ExpoConfig;

afterEach(() => vi.unstubAllEnvs());

type EntitlementsMod = (props: {
  modResults: Record<string, unknown>;
  modRequest: Record<string, unknown>;
}) => Promise<{ modResults: Record<string, unknown> }>;

describe("routine reminders config plugin", () => {
  it("is applied to every build, branded or not", () => {
    for (const brand of [undefined, "lightica"]) {
      vi.stubEnv("APP_ENV", "production");
      vi.stubEnv("EXPO_PUBLIC_APP_BRAND", brand);
      const config = createConfig({ config: {} } as ConfigContext);
      expect(config.plugins).toContain("./lightsoft/routine-reminders/plugin.js");
    }
  });

  it("removes the push entitlement and keeps the others", async () => {
    const config = withoutPushEntitlement({ name: "test", slug: "test" }) as ExpoConfig & {
      mods: { ios: { entitlements: EntitlementsMod } };
    };
    const result = await config.mods.ios.entitlements({
      modResults: {
        "aps-environment": "development",
        "com.apple.developer.associated-domains": ["applinks:example.com"],
      },
      modRequest: { platform: "ios", modName: "entitlements", projectRoot: "/", introspect: true },
    });
    expect(result.modResults).toEqual({
      "com.apple.developer.associated-domains": ["applinks:example.com"],
    });
  });
});
