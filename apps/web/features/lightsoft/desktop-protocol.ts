import { buildDesktopCallbackUrl } from "@multica/views/auth";

// The team client hands desktop logins and "open in desktop" to Lightica, the
// Lightsoft build of the desktop app (apps/desktop/src/shared/lightica.ts),
// so they never land in an official Multica app installed on the same Mac.
export const DESKTOP_PROTOCOL = "lightica";

// Upstream's sign-in handoff link (token plus the desktop's one-time nonce)
// on the Lightica scheme.
export function buildLighticaCallbackUrl(token: string, nonce?: string): string {
  return buildDesktopCallbackUrl(token, nonce).replace(
    /^multica:/,
    `${DESKTOP_PROTOCOL}:`,
  );
}
