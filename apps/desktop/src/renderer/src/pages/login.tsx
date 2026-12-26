import { LoginPage } from "@multica/views/auth";
import { DragStrip } from "@multica/views/platform";
import { LighticaIcon } from "@multica/ui/components/common/lightica-icon";
import { useT } from "@multica/views/i18n";

export function DesktopLoginPage() {
  const { t } = useT("auth");
  // This window cannot use passkeys, so a sign-in that needs one continues in
  // the browser. Saying it is a passkey sign-in keeps the browser from handing
  // back a session it already has for what may be another account.
  const handlePasskeyLogin = () => {
    void window.desktopAPI.startBrowserLogin({ method: "passkey" });
  };

  return (
    <div className="flex h-screen flex-col">
      <DragStrip />
      <LoginPage
        // Lightsoft fork (LIGH-253): Lightica signs in under its own name and mark.
        logo={<LighticaIcon size={48} />}
        title={t(($) => $.signin.title).replace("Multica", "Lightica")}
        onSuccess={() => {
          // Auth store update triggers AppContent re-render → shows DesktopShell.
          // Initial workspace navigation happens in routes.tsx via IndexRedirect.
        }}
        // Lightsoft fork (LIGH-257): no Google button. The team server has no
        // Google OAuth, so it only opened the browser login; the email code
        // signs in here directly.
        onBrowserLogin={handlePasskeyLogin}
      />
    </div>
  );
}
