/**
 * Lightsoft fork (LIGH-1222): add or edit one routine reminder (formSheet).
 * `?id=` edits an existing reminder; without it the sheet creates one. The
 * first save asks for notification permission, which is when iOS shows its
 * prompt.
 */
import { useEffect, useState } from "react";
import { Alert, Pressable, ScrollView, View } from "react-native";
import DateTimePicker from "@react-native-community/datetimepicker";
import { router, useLocalSearchParams } from "expo-router";
import { Text } from "@/components/ui/text";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/text-field";
import { newRoutineId } from "@/lightsoft/routine-reminders/config";
import { requestReminderPermission } from "@/lightsoft/routine-reminders/scheduler";
import { useRoutineStore } from "@/lightsoft/routine-reminders/store";
import { useT } from "@/lib/i18n";

function timeOf(hour: number, minute: number): Date {
  const date = new Date();
  date.setHours(hour, minute, 0, 0);
  return date;
}

export default function RoutineReminderSheet() {
  const { id } = useLocalSearchParams<{ id?: string }>();
  const existing = useRoutineStore((s) => s.routines?.find((r) => r.id === id) ?? null);
  const [title, setTitle] = useState(existing?.title ?? "");
  const [time, setTime] = useState(() => timeOf(existing?.hour ?? 9, existing?.minute ?? 0));
  const [saving, setSaving] = useState(false);
  const { t } = useT("lightsoft");
  const { t: tCommon } = useT();

  // Opened before the list was read (e.g. straight after launch).
  useEffect(() => {
    if (!id) return;
    void useRoutineStore
      .getState()
      .load()
      .then((routines) => {
        const routine = routines.find((r) => r.id === id);
        if (!routine) return;
        setTitle(routine.title);
        setTime(timeOf(routine.hour, routine.minute));
      });
  }, [id]);

  const canSave = title.trim().length > 0 && !saving;

  const onSave = async () => {
    if (!canSave) return;
    setSaving(true);
    try {
      await requestReminderPermission();
      await useRoutineStore.getState().save({
        id: existing?.id ?? newRoutineId(),
        title: title.trim(),
        hour: time.getHours(),
        minute: time.getMinutes(),
        enabled: existing?.enabled ?? true,
      });
      router.back();
    } catch {
      setSaving(false);
      Alert.alert(t("routines.save_failed"));
    }
  };

  const onDelete = () => {
    if (!existing) return;
    Alert.alert(t("routines.delete_confirm", { title: existing.title }), undefined, [
      { text: tCommon("actions.cancel"), style: "cancel" },
      {
        text: tCommon("actions.delete"),
        style: "destructive",
        onPress: () => {
          void useRoutineStore
            .getState()
            .remove(existing.id)
            .then(
              () => router.back(),
              () => Alert.alert(t("routines.save_failed")),
            );
        },
      },
    ]);
  };

  return (
    <View className="flex-1">
      <View className="flex-row items-center justify-between px-4 pt-4 pb-2">
        <Text className="text-base font-semibold text-foreground">
          {existing ? t("routines.edit") : t("routines.new")}
        </Text>
        <Pressable
          onPress={() => void onSave()}
          disabled={!canSave}
          hitSlop={6}
          className="px-2 py-1 rounded-md active:bg-secondary"
        >
          <Text
            className={
              canSave ? "text-sm font-medium text-primary" : "text-sm font-medium text-muted-foreground"
            }
          >
            {tCommon("actions.save")}
          </Text>
        </Pressable>
      </View>

      <ScrollView
        className="flex-1"
        contentContainerClassName="px-4 pb-8 gap-4"
        keyboardShouldPersistTaps="handled"
      >
        <View className="gap-1.5">
          <Text className="text-xs uppercase tracking-wider text-muted-foreground px-1">
            {t("routines.name")}
          </Text>
          <TextField
            value={title}
            onChangeText={setTitle}
            placeholder={t("routines.name_placeholder")}
            autoFocus={!id}
            returnKeyType="done"
            maxLength={120}
          />
        </View>

        <View className="gap-1.5">
          <Text className="text-xs uppercase tracking-wider text-muted-foreground px-1">
            {t("routines.time")}
          </Text>
          <View className="items-center">
            {/* No `locale`: the 12/24-hour clock follows the device settings. */}
            <DateTimePicker
              value={time}
              mode="time"
              display="spinner"
              onChange={(_event, selected) => {
                if (selected) setTime(selected);
              }}
            />
          </View>
        </View>

        {existing ? (
          <Button variant="ghost" onPress={onDelete}>
            <Text className="text-destructive">{t("routines.delete")}</Text>
          </Button>
        ) : null}
      </ScrollView>
    </View>
  );
}
