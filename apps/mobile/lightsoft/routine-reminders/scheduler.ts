/**
 * Turns the routine list into scheduled local notifications. See `config.ts`.
 *
 * Only local notifications are used: no device token, no APNs, no server. The
 * `aps-environment` entitlement that expo-notifications adds is stripped by
 * `plugin.js` for that reason.
 */
import * as Notifications from "expo-notifications";
import { isRoutineNotificationId, routineNotificationPlan, type Routine } from "./config";

export type ReminderPermission = "granted" | "undetermined" | "denied";

function toPermission(status: Notifications.NotificationPermissionsStatus): ReminderPermission {
  const ios = status.ios?.status;
  if (
    status.granted ||
    ios === Notifications.IosAuthorizationStatus.PROVISIONAL ||
    ios === Notifications.IosAuthorizationStatus.EPHEMERAL
  ) {
    return "granted";
  }
  return status.status === "undetermined" ? "undetermined" : "denied";
}

export async function readReminderPermission(): Promise<ReminderPermission> {
  return toPermission(await Notifications.getPermissionsAsync());
}

/** Shows the system prompt the first time; afterwards only reads the answer. */
export async function requestReminderPermission(): Promise<ReminderPermission> {
  const current = await Notifications.getPermissionsAsync();
  if (toPermission(current) !== "undetermined") return toPermission(current);
  return toPermission(
    await Notifications.requestPermissionsAsync({
      ios: { allowAlert: true, allowSound: true, allowBadge: false },
    }),
  );
}

/**
 * Replaces every notification this feature scheduled with one daily
 * notification per enabled routine. Notifications scheduled by anything else
 * are left alone.
 */
export async function syncRoutineNotifications(routines: Routine[]): Promise<void> {
  const scheduled = await Notifications.getAllScheduledNotificationsAsync();
  await Promise.all(
    scheduled
      .filter((request) => isRoutineNotificationId(request.identifier))
      .map((request) => Notifications.cancelScheduledNotificationAsync(request.identifier)),
  );
  for (const item of routineNotificationPlan(routines)) {
    await Notifications.scheduleNotificationAsync({
      identifier: item.identifier,
      content: {
        title: item.title,
        sound: "default",
        data: { kind: "lightica.routine", routineId: item.routineId },
      },
      trigger: {
        type: Notifications.SchedulableTriggerInputTypes.DAILY,
        hour: item.hour,
        minute: item.minute,
      },
    });
  }
}

let presentationConfigured = false;

/**
 * iOS hides notifications that arrive while the app is in the foreground
 * unless the app asks otherwise; a reminder should show either way.
 */
export function configureRoutinePresentation(): void {
  if (presentationConfigured) return;
  presentationConfigured = true;
  Notifications.setNotificationHandler({
    handleNotification: async () => ({
      shouldShowBanner: true,
      shouldShowList: true,
      shouldPlaySound: true,
      shouldSetBadge: false,
    }),
  });
}
