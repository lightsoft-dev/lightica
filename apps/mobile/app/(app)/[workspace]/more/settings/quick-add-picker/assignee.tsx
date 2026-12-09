/** Assignee picker for the quick-add defaults; see ./project.tsx. */
import { router } from "expo-router";
import { AssigneePickerBody } from "@/components/issue/pickers/assignee-picker-body";
import { useWorkspaceStore } from "@/data/workspace-store";
import { useQuickAddDefaults, useQuickAddStore } from "@/lightsoft/quick-add/store";
import { useNativeSearchBar } from "@/lib/use-native-search-bar";
import { useT } from "@/lib/i18n";

export default function QuickAddAssigneePickerRoute() {
  const { t } = useT("issues");
  const slug = useWorkspaceStore((s) => s.currentWorkspaceSlug);
  const defaults = useQuickAddDefaults(slug);
  const query = useNativeSearchBar(t("picker.search_people"), { autoFocus: true });

  return (
    <AssigneePickerBody
      value={
        defaults?.assigneeType && defaults.assigneeId
          ? { type: defaults.assigneeType, id: defaults.assigneeId }
          : null
      }
      query={query}
      onChange={(next) => {
        if (slug) {
          void useQuickAddStore.getState().setDefaults(slug, {
            assigneeType: next?.type ?? null,
            assigneeId: next?.id ?? null,
          });
        }
        router.back();
      }}
    />
  );
}
