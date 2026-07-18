import { getToken } from '@/api/client'
import { useAuth } from '@/hooks/use-auth'
import { useCmdSkipAuth } from '@/lib/config-store'

export type CmdFeatureAccess = 'allowed' | 'denied' | 'pending'

// Access to the local-tool features (tool / speedtest / transfer):
// - LSDB_CMD_SKIP_AUTH on  → open to everyone.
// - LSDB_CMD_SKIP_AUTH off → available only to signed-in users (the endpoints
//   require auth; a logged-in user is authorized, so the menus/pages appear
//   after a successful login).
// 'pending' while config or auth is still resolving, so callers can wait
// instead of flashing/redirecting.
export function useCmdFeatureAccess(): CmdFeatureAccess {
  const cmdSkipAuth = useCmdSkipAuth()
  const { isAuthenticated, loading } = useAuth()

  if (cmdSkipAuth === true) return 'allowed' // open to all, no login needed
  if (isAuthenticated) return 'allowed' // signed in → allowed even when the flag is off
  // Re-validating an existing session on a hard refresh: treat as allowed
  // optimistically (mirrors ProtectedRoute) so a logged-in user isn't hidden/
  // redirected before authCurrent resolves.
  if (loading && getToken()) return 'allowed'
  // Still determining the flag or the auth state — don't decide yet.
  if (cmdSkipAuth === undefined || loading) return 'pending'
  // Flag known off and definitely not signed in.
  return 'denied'
}

/** Convenience boolean for menus: only a resolved 'allowed' shows the entries. */
export function useCmdFeatureVisible(): boolean {
  return useCmdFeatureAccess() === 'allowed'
}
