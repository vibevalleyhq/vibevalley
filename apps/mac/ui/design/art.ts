// Papertrails static asset URLs rooted at the host's `assets/` directory (`host.assetsDir`).
export {
  connectorEmblemUrl,
  engineLogoUrl,
  orchestratorPortraitUrl,
  ownerPortraitUrl,
  providerLogoUrl,
  ROLE_AVATARS,
  roleAvatarUrl,
  speciesPortraitUrl,
} from "@vibevalley/ui/agent";

import { useDesignHost } from "./host";

/** Root `assets/` folder on disk, undefined until the host answers (or when unavailable). */
export function useAssetsDir(): () => string | undefined {
  return useDesignHost().useAssetsDir();
}
