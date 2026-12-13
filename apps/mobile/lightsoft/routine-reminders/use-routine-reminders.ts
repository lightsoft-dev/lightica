import { useEffect } from "react";
import { AppState } from "react-native";
import { configureRoutinePresentation } from "./scheduler";
import { useRoutineStore } from "./store";

function applyQuietly() {
  void useRoutineStore
    .getState()
    .apply()
    .catch((error: unknown) => {
      console.warn("[routine-reminders] could not apply the schedule", error);
    });
}

/**
 * Mounted from the workspace layout. Lets reminders show while the app is
 * open, and re-applies the stored list on launch and whenever the app returns
 * to the foreground, so the schedule recovers when iOS has dropped it
 * (reinstall, restore from backup) and starts as soon as notifications are
 * allowed in the Settings app.
 */
export function useRoutineReminders() {
  useEffect(() => {
    configureRoutinePresentation();
    applyQuietly();
    const sub = AppState.addEventListener("change", (status) => {
      if (status === "active") applyQuietly();
    });
    return () => sub.remove();
  }, []);
}
