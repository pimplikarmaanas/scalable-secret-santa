import { lazy } from 'react';
import { createBrowserRouter } from 'react-router';
import { RequireGuest } from './auth/guest';
import { RequireHost } from './auth/host';
import { Placeholder } from './pages/Placeholder';
import { GuestAllVideos, HostAllVideos } from './pages/AllVideos';
import CreateEvent from './pages/CreateEvent';
import Dashboard from './pages/Dashboard';
import EditEvent from './pages/EditEvent';
import Events from './pages/Events';
import GuestHome from './pages/GuestHome';
import Join from './pages/Join';
import Notes from './pages/Notes';
import Party from './pages/Party';
import Santee from './pages/Santee';
import Video from './pages/Video';
import Landing from './pages/Landing';
import SignIn from './pages/SignIn';
import SignInName from './pages/SignInName';

// Dev only: every shared component on one page. Not in the production build.
const Kit = import.meta.env.DEV ? lazy(() => import('./pages/Kit')) : null;

// Every screen from flockmas-design/HANDOFF.md and design/Additions.html.
// Placeholders are replaced as each screen is built.
const page = (title: string, design: string) => <Placeholder title={title} design={design} />;

export const router = createBrowserRouter([
  { path: '/', element: <Landing /> },

  // Host
  { path: '/signin', element: <SignIn /> },
  {
    element: <RequireHost allowNoName />,
    children: [{ path: '/signin/name', element: <SignInName /> }],
  },
  {
    element: <RequireHost />,
    children: [
      { path: '/events', element: <Events /> },
      { path: '/events/new', element: <CreateEvent /> },
      { path: '/events/:eventId', element: <Dashboard /> },
      { path: '/events/:eventId/edit', element: <EditEvent /> },
      { path: '/events/:eventId/party', element: <Party /> },
      { path: '/events/:eventId/videos', element: <HostAllVideos /> },
    ],
  },

  // Guest (invite link)
  { path: '/join', element: <Join /> },
  {
    element: <RequireGuest />,
    children: [
      { path: '/me', element: <GuestHome /> },
      { path: '/me/santee', element: <Santee /> },
      { path: '/me/video', element: <Video /> },
      { path: '/me/notes', element: <Notes /> },
      { path: '/me/videos', element: <GuestAllVideos /> },
    ],
  },

  ...(Kit ? [{ path: '/dev/kit', element: <Kit /> }] : []),
  { path: '*', element: page('Not found', '—') },
]);
