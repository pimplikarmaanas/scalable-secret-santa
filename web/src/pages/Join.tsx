import { useEffect } from 'react';
import { Navigate, useNavigate, useSearchParams } from 'react-router';
import { tokens } from '../api/client';
import { ExpiredLink } from '../auth/guest';

// /join?token=inv_…: the link in the invite email. Keep the token, then go to
// the guest's home with the token out of the address bar (so it isn't shared
// by copying the URL or left in screenshots). /me checks it's still valid.
export default function Join() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const token = params.get('token');
  const valid = !!token && token.startsWith('inv_');

  useEffect(() => {
    if (valid) {
      tokens.setGuest(token);
      navigate('/me', { replace: true });
    }
  }, [valid, token, navigate]);

  if (valid) return null;
  // No token: someone who joined before on this device can carry on.
  return tokens.guest() ? <Navigate to="/me" replace /> : <ExpiredLink />;
}
