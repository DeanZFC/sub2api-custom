import { describe, expect, it } from "vitest";

import {
  getGroupForcedOpenAIFast,
  getGroupForcedOpenAIUltrafast,
  groupOpenAIFastFlagsToAPI,
  normalizeGroupOpenAIFast,
  supportsGroupOpenAIFast,
} from "../groupsOpenAIFast";
import en from "@/i18n/locales/en/admin/overview";
import zh from "@/i18n/locales/zh/admin/overview";

describe("groupsOpenAIFast", () => {
  it("supports OpenAI and composite groups", () => {
    expect(supportsGroupOpenAIFast("openai")).toBe(true);
    expect(supportsGroupOpenAIFast("composite")).toBe(true);
    expect(supportsGroupOpenAIFast("anthropic")).toBe(false);
  });

  it("clears stale enabled state on unsupported platforms", () => {
    expect(normalizeGroupOpenAIFast("openai", true)).toBe(true);
    expect(normalizeGroupOpenAIFast("composite", true)).toBe(true);
    expect(normalizeGroupOpenAIFast("anthropic", true)).toBe(false);
    expect(normalizeGroupOpenAIFast("openai", false)).toBe(false);
  });

  it("reads the two independent official flags", () => {
    expect(getGroupForcedOpenAIFast({ platform: "openai", force_openai_fast: true })).toBe(true);
    expect(getGroupForcedOpenAIUltrafast({ platform: "openai", force_openai_ultrafast: true })).toBe(true);
    expect(getGroupForcedOpenAIFast({ platform: "openai", force_openai_fast: true, force_openai_service_tier: "ultrafast" })).toBe(false);
    expect(getGroupForcedOpenAIUltrafast({ platform: "openai", force_openai_ultrafast: true, force_openai_service_tier: "priority" })).toBe(false);
  });

  it("maps legacy forced tiers to their corresponding switch when reading", () => {
    const legacyFast = { platform: "openai", force_openai_service_tier: "priority" as const };
    expect(getGroupForcedOpenAIFast(legacyFast)).toBe(true);
    expect(getGroupForcedOpenAIUltrafast(legacyFast)).toBe(false);
    const legacyUltrafast = { platform: "openai", force_openai_service_tier: "ultrafast" as const };
    expect(getGroupForcedOpenAIFast(legacyUltrafast)).toBe(false);
    expect(getGroupForcedOpenAIUltrafast(legacyUltrafast)).toBe(true);
  });

  it("serializes independent official switches without a legacy tier override", () => {
    expect(groupOpenAIFastFlagsToAPI("openai", true, true)).toEqual({ force_openai_fast: true, force_openai_ultrafast: true });
    expect(groupOpenAIFastFlagsToAPI("openai", true, false)).toEqual({ force_openai_fast: true, force_openai_ultrafast: false });
    expect(groupOpenAIFastFlagsToAPI("anthropic", true, true)).toEqual({ force_openai_fast: false, force_openai_ultrafast: false });
  });

  it("provides localized Fast and Ultra Fast switch labels", () => {
    for (const locale of [zh, en]) {
      expect(locale.groups.openaiFast.force).toEqual(expect.any(String));
      expect(locale.groups.openaiFast.forceUltrafast).toContain("Ultra Fast");
      expect(locale.groups.openaiFast.ultrafastHint).toContain("Ultra Fast");
      expect(locale.groups.openaiFast.free).toContain("Fast");
      expect(locale.groups.openaiFast.freeUltrafast).toContain("Ultra Fast");
    }
  });
});
