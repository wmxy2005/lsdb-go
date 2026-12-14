import { RouteErrorFallback } from '@/components/common/AppErrorBoundary';
import { ProtectedRoute } from '@/components/ProtectedRoute';
import { CmdFeatureRoute } from '@/components/CmdFeatureRoute';
import { MasterLayout } from '@/layouts/MasterLayout';
import ItemsPage from '@/pages/ItemsPage';
import { lazy } from 'react';
import { Navigate, createBrowserRouter } from 'react-router-dom';

// Code-split the heavier / less-frequent routes so the landing page (/items)
// doesn't pull in xgplayer, photoswipe or chart.js on first load.
const ItemDetailPage = lazy(() => import('@/pages/ItemDetailPage'));
const LoginPage = lazy(() => import('@/pages/LoginPage'));
const ChangePasswordPage = lazy(() => import('@/pages/ChangePasswordPage'));
const RolePage = lazy(() => import('@/pages/RolePage'));
const SpeedTestPage = lazy(() => import('@/pages/SpeedTestPage'));
const ToolPage = lazy(() => import('@/pages/ToolPage'));
const SchedulePage = lazy(() => import('@/pages/SchedulePage'));
const TransferPage = lazy(() => import('@/pages/TransferPage'));
const StatsPage = lazy(() => import('@/pages/StatsPage'));
const ItemMatchSettingsPage = lazy(() => import('@/pages/ItemMatchSettingsPage'));
const ItemReferenceSettingsPage = lazy(() => import('@/pages/ItemReferenceSettingsPage'));
const NotFoundPage = lazy(() => import('@/pages/NotFoundPage'));

export const router = createBrowserRouter([
  {
    path: '/',
    errorElement: <RouteErrorFallback />,
    children: [
      { index: true, element: <Navigate to="/items" replace /> },
      {
        element: <MasterLayout />,
        children: [
          { path: 'login', element: <LoginPage /> },
          { path: 'change-password', element: <ProtectedRoute><ChangePasswordPage /></ProtectedRoute> },
          { path: 'tool', element: <CmdFeatureRoute><ToolPage /></CmdFeatureRoute> },
          { path: 'schedules', element: <CmdFeatureRoute><SchedulePage /></CmdFeatureRoute> },
          { path: 'speedTest', element: <CmdFeatureRoute><SpeedTestPage /></CmdFeatureRoute> },
          { path: 'transfer', element: <CmdFeatureRoute><TransferPage /></CmdFeatureRoute> },
          { path: 'items', element: <ProtectedRoute><ItemsPage /></ProtectedRoute> },
          { path: 'stats', element: <ProtectedRoute><StatsPage /></ProtectedRoute> },
          { path: 'settings/items-match', element: <ProtectedRoute><ItemMatchSettingsPage /></ProtectedRoute> },
          { path: 'settings/items-reference', element: <ProtectedRoute><ItemReferenceSettingsPage /></ProtectedRoute> },
          { path: 'items/role/:id', element: <ProtectedRoute><RolePage /></ProtectedRoute> },
          { path: 'items/:itemId', element: <ProtectedRoute><ItemDetailPage /></ProtectedRoute> },
          { path: '*', element: <NotFoundPage /> },
        ],
      },
    ],
  },
]);
