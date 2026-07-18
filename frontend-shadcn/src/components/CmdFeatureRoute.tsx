import { Navigate } from 'react-router-dom'
import { Skeleton } from '@/components/ui/skeleton'
import { useCmdFeatureAccess } from '@/hooks/use-cmd-feature'

// Gates the local-tool features (tool / speedtest / transfer). Open to everyone
// when LSDB_CMD_SKIP_AUTH is on; when it's off the endpoints require auth, so the
// page is shown to signed-in users and a direct URL visit by an anonymous user is
// redirected home. While config/auth is still resolving it renders a placeholder
// instead of deciding, so neither an open deployment nor a logged-in user is
// wrongly redirected before things settle.
export function CmdFeatureRoute({ children }: { children: React.ReactNode }) {
  const access = useCmdFeatureAccess()

  if (access === 'pending') {
    return (
      <div className="mx-auto max-w-screen-2xl space-y-4 p-6">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }

  if (access === 'denied') {
    return <Navigate to="/items" replace />
  }

  return children
}
