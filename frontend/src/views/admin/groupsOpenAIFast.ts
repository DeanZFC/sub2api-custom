import type { GroupOpenAIServiceTier } from "@/types";

export function supportsGroupOpenAIFast(platform: string): boolean {
  return platform === "openai" || platform === "composite";
}

export function normalizeGroupOpenAIFast(platform: string, enabled: boolean): boolean {
  return supportsGroupOpenAIFast(platform) && enabled;
}

export function getGroupForcedOpenAIFast(group: {
  platform: string;
  force_openai_service_tier?: GroupOpenAIServiceTier;
  force_openai_fast?: boolean;
}): boolean {
  if (!supportsGroupOpenAIFast(group.platform)) return false;
  if (group.force_openai_service_tier === "priority") return true;
  if (group.force_openai_service_tier === "ultrafast") return false;
  return group.force_openai_fast ?? false;
}

export function getGroupForcedOpenAIUltrafast(group: {
  platform: string;
  force_openai_service_tier?: GroupOpenAIServiceTier;
  force_openai_ultrafast?: boolean;
}): boolean {
  if (!supportsGroupOpenAIFast(group.platform)) return false;
  if (group.force_openai_service_tier === "ultrafast") return true;
  if (group.force_openai_service_tier === "priority") return false;
  return group.force_openai_ultrafast ?? false;
}

export function groupOpenAIFastFlagsToAPI(
  platform: string,
  forceFast: boolean,
  forceUltrafast: boolean,
) {
  return {
    force_openai_fast: normalizeGroupOpenAIFast(platform, forceFast),
    force_openai_ultrafast: normalizeGroupOpenAIFast(platform, forceUltrafast),
  };
}
