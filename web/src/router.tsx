import { lazy, Suspense, type ComponentType } from 'react';
import { createBrowserRouter } from 'react-router';
import { RequireGuest } from './auth/guest';
import { RequireHost } from './auth/host';
import { Loading } from './components/Feedback';
import Join from './pages/Join';
import Landing from './pages/Landing';
import RouteError from './pages/RouteError';

// The landing page and /join (the invite link) load with the app; every other
// page is its own file, fetched when first visited, so a guest's phone never
// downloads the host's pages and the other way round.
function page(load: () => Promise<{ default: ComponentType }>) {
  const Page = lazy(load);
  return (
    <Suspense fallback={<Loading className="paper min-h-screen" />}>
      <Page />
    </Suspense>
  );
}

export const router = createBrowserRouter([{
  // Any page that fails to load or render shows RouteError instead of the router's raw error.
  errorElement: <RouteError />,
  children: [
  { path: '/', element: <Landing /> },

  // Host
  { path: '/signin', element: page(() => import('./pages/SignIn')) },
  {
    element: <RequireHost allowNoName />,
    children: [{ path: '/signin/name', element: page(() => import('./pages/SignInName')) }],
  },
  {
    element: <RequireHost />,
    children: [
      { path: '/events', element: page(() => import('./pages/Events')) },
      { path: '/events/new', element: page(() => import('./pages/CreateEvent')) },
      { path: '/events/:eventId', element: page(() => import('./pages/Dashboard')) },
      { path: '/events/:eventId/edit', element: page(() => import('./pages/EditEvent')) },
      { path: '/events/:eventId/party', element: page(() => import('./pages/Party')) },
      { path: '/events/:eventId/videos', element: page(() => import('./pages/AllVideos').then((m) => ({ default: m.HostAllVideos }))) },
    ],
  },

  // Guest (invite link)
  { path: '/join', element: <Join /> },
  {
    element: <RequireGuest />,
    children: [
      { path: '/me', element: page(() => import('./pages/GuestHome')) },
      { path: '/me/santee', element: page(() => import('./pages/Santee')) },
      { path: '/me/video', element: page(() => import('./pages/Video')) },
      { path: '/me/messages', element: page(() => import('./pages/Messages')) },
      { path: '/me/videos', element: page(() => import('./pages/AllVideos').then((m) => ({ default: m.GuestAllVideos }))) },
    ],
  },

  // Dev only: every shared component on one page. Not in the production build.
  ...(import.meta.env.DEV ? [{ path: '/dev/kit', element: page(() => import('./pages/Kit')) }] : []),
  { path: '*', element: page(() => import('./pages/NotFound')) },
  ],
}]);
