"use client";

import { configureSecretsService } from "@multica/core/lightsoft/secrets";

// Lightsoft team client: pages that call the secrets service (lightsoft/secrets)
// render this so it is configured before their first query. Production shares
// the team client origin; local web dev points it at the service's own port.
configureSecretsService({
  baseUrl: process.env.NEXT_PUBLIC_LIGHTSOFT_SECRETS_URL ?? "/lightsoft-secrets",
});

export function LightsoftSecretsServiceConfig() {
  return null;
}
