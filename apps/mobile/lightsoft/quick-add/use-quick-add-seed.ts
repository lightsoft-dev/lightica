import { useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { agentListOptions } from "@/data/queries/agents";
import { projectListOptions } from "@/data/queries/projects";
import { seedQuickAddDefaults } from "./config";
import { useQuickAddStore } from "./store";

/**
 * Writes a workspace's first quick-add defaults once its projects and agents
 * are known, so the Shortcuts action works before the user ever opens the
 * settings screen. A workspace that already has defaults is left alone.
 * Mounted from the workspace layout.
 */
export function useQuickAddSeed(wsId: string | null, slug: string | null) {
  const config = useQuickAddStore((s) => s.config);
  const seeded = !!slug && !!config?.workspaces[slug];
  const needsSeed = !!wsId && !!slug && !!config && !seeded;
  const { data: projects } = useQuery({ ...projectListOptions(wsId), enabled: needsSeed });
  const { data: agents } = useQuery({ ...agentListOptions(wsId), enabled: needsSeed });

  useEffect(() => {
    void useQuickAddStore.getState().load();
  }, []);

  useEffect(() => {
    if (!needsSeed || !slug || !projects || !agents) return;
    void useQuickAddStore.getState().setDefaults(
      slug,
      seedQuickAddDefaults({
        projects,
        agents,
        projectName: process.env.EXPO_PUBLIC_QUICK_ADD_DEFAULT_PROJECT,
        agentName: process.env.EXPO_PUBLIC_QUICK_ADD_DEFAULT_AGENT,
      }),
    );
  }, [needsSeed, slug, projects, agents]);
}
