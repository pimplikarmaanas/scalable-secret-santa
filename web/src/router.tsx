import { lazy } from 'react';
import { createBrowserRouter } from 'react-router';
import { RequireHost } from './auth/host';
import { Placeholder } from './pages/Placeholder';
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
      { path: '/events', element: page('Your events', 'Events') },
      { path: '/events/new', element: page('Create event', 'CreateEvent, Additions B') },
      { path: '/events/:eventId', element: page('Dashboard', 'Dashboard, Additions C–E') },
      { path: '/events/:eventId/edit', element: page('Edit event', 'Additions C') },
      { path: '/events/:eventId/party', element: page('Party reveal', 'Party, PartyStart, PartyUnlock') },
      { path: '/events/:eventId/videos', element: page('Every pair', 'Additions G') },
    ],
  },

  // Guest (invite link)
  { path: '/join', element: page('Joining…', 'States: expired link') },
  { path: '/me', element: page('Home', 'Reveal, States: before the draw, Additions F') },
  { path: '/me/santee', element: page('Santee', 'Santee') },
  { path: '/me/video', element: page('Video', 'Video, VideoReceive, VideoStates') },
  { path: '/me/notes', element: page('Notes', 'Messages') },
  { path: '/me/videos', element: page('Who had whom', 'AllVideos') },

  ...(Kit ? [{ path: '/dev/kit', element: <Kit /> }] : []),
  { path: '*', element: page('Not found', '—') },
]);
