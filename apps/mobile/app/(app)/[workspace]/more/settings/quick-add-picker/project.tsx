/**
 * Project picker for the quick-add defaults. Same body and native search
 * header as `new-issue-picker/project.tsx`; writes the quick-add store.
 */
import { router } from "expo-router";
import { useQuery } from "@tanstack/react-query";
import { ProjectPickerBody } from "@/components/issue/pickers/project-picker-body";
import { projectListOptions } from "@/data/queries/projects";
import { useWorkspaceStore } from "@/data/workspace-store";
import { useQuickAddDefaults, useQuickAddStore } from "@/lightsoft/quick-add/store";
import { useNativeSearchBar } from "@/lib/use-native-search-bar";
import { useT } from "@/lib/i18n";

export default function QuickAddProjectPickerRoute() {
  const { t } = useT("issues");
  const wsId = useWorkspaceStore((s) => s.currentWorkspaceId);
  const slug = useWorkspaceStore((s) => s.currentWorkspaceSlug);
  const defaults = useQuickAddDefaults(slug);
  const { data: projects = [] } = useQuery(projectListOptions(wsId));
  const query = useNativeSearchBar(t("picker.search_projects"), { autoFocus: true });

  return (
    <ProjectPickerBody
      value={projects.find((p) => p.id === defaults?.projectId) ?? null}
      query={query}
      onChange={(next) => {
        if (slug) {
          void useQuickAddStore.getState().setDefaults(slug, { projectId: next?.id ?? null });
        }
        router.back();
      }}
    />
  );
}
