import { AppErrorBoundary } from '@/components/common/AppErrorBoundary';
import { router } from '@/routes';
import { refreshResListsFromServer } from '@/api/config';
import { AuthProvider } from '@/hooks/use-auth';
import { QueryProvider } from '@/providers/QueryProvider';
import { ThemeProvider } from '@/providers/ThemeProvider';
import { NuqsAdapter } from 'nuqs/adapters/react-router/v6';
import { useEffect } from 'react';
import { RouterProvider } from 'react-router-dom';
import { Toaster } from 'sonner';

export default function App() {
  // Cache-first: the store renders instantly from localStorage / bundled CONFIG;
  // pull the authoritative resource lists from the DB once in the background.
  useEffect(() => {
    void refreshResListsFromServer();
  }, []);

  return (
    <ThemeProvider>
      <AppErrorBoundary>
        <QueryProvider>
          <AuthProvider>
            <NuqsAdapter>
              <RouterProvider router={router} />
              <Toaster richColors position="top-center" />
            </NuqsAdapter>
          </AuthProvider>
        </QueryProvider>
      </AppErrorBoundary>
    </ThemeProvider>
  );
}
