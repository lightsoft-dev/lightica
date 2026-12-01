import { SettingsPage } from "@multica/views/settings";
import { LightsoftSecretsServiceConfig } from "../../../../features/lightsoft/secrets-service-config";

export default function Page() {
  return (
    <>
      {/* Lightsoft fork (LIGH-576): the account tab's GitHub connection uses the secrets service. */}
      <LightsoftSecretsServiceConfig />
      <SettingsPage />
    </>
  );
}
