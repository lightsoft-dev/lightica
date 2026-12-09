/** Status picker for the quick-add defaults; see ./project.tsx. */
import { router } from "expo-router";
import { StatusPickerBody } from "@/components/issue/pickers/status-picker-body";
import { useWorkspaceStore } from "@/data/workspace-store";
import { FALLBACK_DEFAULTS } from "@/lightsoft/quick-add/config";
import { useQuickAddDefaults, useQuickAddStore } from "@/lightsoft/quick-add/store";

export default function QuickAddStatusPickerRoute() {
  const slug = useWorkspaceStore((s) => s.currentWorkspaceSlug);
  const defaults = useQuickAddDefaults(slug);

  return (
    <StatusPickerBody
      value={defaults?.status ?? FALLBACK_DEFAULTS.status}
      onChange={(next) => {
        if (slug) void useQuickAddStore.getState().setDefaults(slug, { status: next });
        router.back();
      }}
    />
  );
}
