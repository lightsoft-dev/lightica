/**
 * Lightsoft fork (LIGH-834): defaults for the "Add task" Shortcuts action —
 * the project, status and assignee attached to every issue it creates in this
 * workspace. Values live on the device (`lightsoft/quick-add/store.ts`), not
 * on the server; the native action reads them directly.
 */
import { Pressable, ScrollView, View } from "react-native";
import { Ionicons } from "@expo/vector-icons";
import { router } from "expo-router";
import { useQuery } from "@tanstack/react-query";
import { Text } from "@/components/ui/text";
import { Separator } from "@/components/ui/separator";
import { projectListOptions } from "@/data/queries/projects";
import { useActorLookup } from "@/data/use-actor-name";
import { useWorkspaceStore } from "@/data/workspace-store";
import { FALLBACK_DEFAULTS } from "@/lightsoft/quick-add/config";
import { useQuickAddDefaults } from "@/lightsoft/quick-add/store";
import { useIssueStatuses } from "@/lib/use-issue-statuses";
import { THEME } from "@/lib/theme";
import { useColorScheme } from "@/lib/use-color-scheme";
import { useT } from "@/lib/i18n";

const STEPS = ["step_open", "step_action", "step_title", "step_run"] as const;

export default function QuickAddSettingsScreen() {
  const wsId = useWorkspaceStore((s) => s.currentWorkspaceId);
  const slug = useWorkspaceStore((s) => s.currentWorkspaceSlug);
  const defaults = useQuickAddDefaults(slug) ?? FALLBACK_DEFAULTS;
  const { data: projects = [] } = useQuery(projectListOptions(wsId));
  const { getName } = useActorLookup();
  const statuses = useIssueStatuses();
  const { colorScheme } = useColorScheme();
  const { t } = useT("lightsoft");
  const { t: tIssues } = useT("issues");
  const chevronColor = THEME[colorScheme].mutedForeground;

  const project = projects.find((p) => p.id === defaults.projectId);
  const rows = [
    {
      key: "project",
      label: t("quick_add.project"),
      value: project?.title ?? tIssues("picker.no_project"),
    },
    {
      key: "status",
      label: t("quick_add.status"),
      value: statuses.labelOf(defaults.status),
    },
    {
      key: "assignee",
      label: t("quick_add.assignee"),
      value:
        defaults.assigneeType && defaults.assigneeId
          ? getName(defaults.assigneeType, defaults.assigneeId)
          : tIssues("picker.unassigned"),
    },
  ];

  return (
    <ScrollView
      className="flex-1 bg-background"
      contentContainerClassName="px-4 py-4 gap-6"
    >
      <Section title={t("quick_add.defaults")} description={t("quick_add.defaults_description")}>
        {rows.map((row, idx) => (
          <View key={row.key}>
            <Pressable
              onPress={() =>
                router.push(`/${slug}/more/settings/quick-add-picker/${row.key}`)
              }
              className="flex-row items-center px-4 py-3.5 active:bg-secondary gap-3"
            >
              <Text className="text-base font-medium text-foreground">{row.label}</Text>
              <Text
                className="flex-1 text-base text-muted-foreground text-right"
                numberOfLines={1}
              >
                {row.value}
              </Text>
              <Ionicons name="chevron-forward" size={18} color={chevronColor} />
            </Pressable>
            {idx < rows.length - 1 ? <Separator /> : null}
          </View>
        ))}
      </Section>

      <Section title={t("quick_add.shortcut")}>
        <View className="px-4 py-3.5 gap-2">
          {STEPS.map((step, idx) => (
            <View key={step} className="flex-row gap-2">
              <Text className="text-sm text-muted-foreground">{`${idx + 1}.`}</Text>
              <Text className="flex-1 text-sm text-foreground">
                {t(`quick_add.${step}`)}
              </Text>
            </View>
          ))}
        </View>
      </Section>
    </ScrollView>
  );
}

function Section({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <View className="gap-2">
      <View className="px-1">
        <Text className="text-xs uppercase tracking-wider text-muted-foreground">
          {title}
        </Text>
        {description ? (
          <Text className="text-xs text-muted-foreground mt-1">{description}</Text>
        ) : null}
      </View>
      <View className="rounded-md border border-border bg-card overflow-hidden">
        {children}
      </View>
    </View>
  );
}
