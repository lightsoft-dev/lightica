// @vitest-environment node
import { describe, expect, it } from "vitest";
import { brandResources } from "./brand";

describe("brandResources", () => {
  const resources = {
    en: { auth: { login: { title: "Sign in to Multica" } }, list: ["Multica", 1] },
  };

  it("renames the product in nested strings for the Lightica build", () => {
    expect(brandResources(resources, true)).toEqual({
      en: { auth: { login: { title: "Sign in to Lightica" } }, list: ["Lightica", 1] },
    });
  });

  it("returns the resources untouched for the upstream build", () => {
    expect(brandResources(resources, false)).toBe(resources);
  });
});
