import { useEffect } from 'react';
import { Navigate, useNavigate, useSearchParams } from 'react-router';
import { tokens } from '../api/client';
import { ExpiredLink } from '../auth/guest';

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
  return tokens.guest() ? <Navigate to="/me" replace /> : <ExpiredLink />;
}
