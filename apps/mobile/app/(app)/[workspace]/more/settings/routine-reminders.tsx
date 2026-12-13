/**
 * Lightsoft fork (LIGH-1222): daily routine reminders. Each reminder is a
 * local notification scheduled on this phone (`lightsoft/routine-reminders/`);
 * nothing is stored on the server. Rows open the edit sheet
 * (`routine-reminder.tsx`), like the Clock app's alarm list; the switch pauses
 * a reminder without deleting it.
 */
import { useCallback, useEffect, useState } from "react";
import { Alert, AppState, Linking, Pressable, ScrollView, View } from "react-native";
import { router } from "expo-router";
import { Text } from "@/components/ui/text";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { Switch } from "@/components/ui/switch";
import { useWorkspaceStore } from "@/data/workspace-store";
import { MAX_ROUTINES, formatRoutineTime } from "@/lightsoft/routine-reminders/config";
import {
  readReminderPermission,
  requestReminderPermission,
  type ReminderPermission,
} from "@/lightsoft/routine-reminders/scheduler";
import { useRoutineStore } from "@/lightsoft/routine-reminders/store";
import { useT } from "@/lib/i18n";

export default function RoutineRemindersScreen() {
  const slug = useWorkspaceStore((s) => s.currentWorkspaceSlug);
  const routines = useRoutineStore((s) => s.routines);
  const [permission, setPermission] = useState<ReminderPermission | null>(null);
  const { t } = useT("lightsoft");

  const refreshPermission = useCallback(() => {
    void readReminderPermission().then(setPermission, () => setPermission(null));
  }, []);

  // Re-read when the user comes back from the Settings app.
  useEffect(() => {
    void useRoutineStore.getState().load();
    refreshPermission();
    const sub = AppState.addEventListener("change", (status) => {
      if (status === "active") refreshPermission();
    });
    return () => sub.remove();
  }, [refreshPermission]);

  const onAllow = async () => {
    try {
      const next = await requestReminderPermission();
      setPermission(next);
      if (next === "granted") await useRoutineStore.getState().apply();
    } catch {
      refreshPermission();
    }
  };

  const onToggle = (id: string, enabled: boolean) => {
    useRoutineStore
      .getState()
      .setEnabled(id, enabled)
      .catch(() => Alert.alert(t("routines.save_failed")));
  };

  const openEditor = (id?: string) =>
    router.push(
      id
        ? `/${slug}/more/settings/routine-reminder?id=${encodeURIComponent(id)}`
        : `/${slug}/more/settings/routine-reminder`,
    );

  const list = routines ?? [];
  const atLimit = list.length >= MAX_ROUTINES;

  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="px-4 py-4 gap-6">
      {permission === "undetermined" || permission === "denied" ? (
        <View className="rounded-md border border-border bg-card px-4 py-3.5 gap-3">
          <Text className="text-sm text-foreground">
            {permission === "undetermined"
              ? t("routines.permission_undetermined")
              : t("routines.permission_denied")}
          </Text>
          <Button
            variant="outline"
            size="sm"
            className="self-start"
            onPress={() => void (permission === "undetermined" ? onAllow() : Linking.openSettings())}
          >
            <Text>
              {permission === "undetermined"
                ? t("routines.permission_allow")
                : t("routines.open_settings")}
            </Text>
          </Button>
        </View>
      ) : null}

      <View className="gap-2">
        <View className="px-1">
          <Text className="text-xs uppercase tracking-wider text-muted-foreground">
            {t("routines.list")}
          </Text>
          <Text className="text-xs text-muted-foreground mt-1">
            {t("routines.list_description")}
          </Text>
        </View>
        <View className="rounded-md border border-border bg-card overflow-hidden">
          {list.length === 0 ? (
            <Text className="px-4 py-3.5 text-sm text-muted-foreground">
              {t("routines.empty")}
            </Text>
          ) : (
            list.map((routine, idx) => (
              <View key={routine.id}>
                <View className="flex-row items-center pr-4 gap-3">
                  <Pressable
                    onPress={() => openEditor(routine.id)}
                    className="flex-1 flex-row items-center pl-4 py-3 gap-3 active:bg-secondary"
                  >
                    <Text
                      className={
                        routine.enabled
                          ? "text-lg font-semibold text-foreground"
                          : "text-lg font-semibold text-muted-foreground"
                      }
                      style={{ fontVariant: ["tabular-nums"] }}
                    >
                      {formatRoutineTime(routine.hour, routine.minute)}
                    </Text>
                    <Text
                      className={
                        routine.enabled
                          ? "flex-1 text-base text-foreground"
                          : "flex-1 text-base text-muted-foreground"
                      }
                      numberOfLines={2}
                    >
                      {routine.title}
                    </Text>
                  </Pressable>
                  <Switch
                    checked={routine.enabled}
                    onCheckedChange={(checked) => onToggle(routine.id, checked)}
                  />
                </View>
                {idx < list.length - 1 ? <Separator /> : null}
              </View>
            ))
          )}
        </View>
      </View>

      <View className="gap-2">
        <Button variant="outline" disabled={atLimit} onPress={() => openEditor()}>
          <Text>{t("routines.add")}</Text>
        </Button>
        {atLimit ? (
          <Text className="text-xs text-muted-foreground text-center">
            {t("routines.limit", { count: MAX_ROUTINES })}
          </Text>
        ) : null}
      </View>
    </ScrollView>
  );
}
