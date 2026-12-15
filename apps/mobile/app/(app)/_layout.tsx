import { ActivityIndicator, View } from "react-native";
import { Stack, Redirect } from "expo-router";
import { useAuthStore } from "@/data/auth-store";

/**
 * Auth-required layout. Redirects to /login when no user is loaded.
 *
 * Workspace membership is enforced one level deeper at [workspace]/_layout —
 * not here — because select-workspace.tsx itself is auth-required but
 * workspace-less.
 */
export default function AppLayout() {
  const user = useAuthStore((s) => s.user);
  // Lightsoft fork (LIGH-1482): a link that starts the app on a workspace
  // route (the home screen widget, the "Add Task" shortcut) renders this
  // layout while the stored session is still being restored. Redirecting then
  // would drop the link at the sign-in screen, so wait as app/index.tsx does.
  const isLoading = useAuthStore((s) => s.isLoading);
  if (isLoading) {
    return (
      <View className="flex-1 items-center justify-center bg-background">
        <ActivityIndicator />
      </View>
    );
  }
  if (!user) return <Redirect href="/login" />;
  return <Stack screenOptions={{ headerShown: false }} />;
}
