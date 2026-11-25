import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { RouterProvider } from 'react-router';
import { router } from './router';
import { ToastProvider } from './components/Toast';
import { HostProvider } from './auth/host';
import './styles/app.css';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ToastProvider>
      <HostProvider>
        <RouterProvider router={router} />
      </HostProvider>
    </ToastProvider>
  </StrictMode>,
);
