import { useHost } from '../auth/host';
import { Avatar } from '../components/Avatar';
import { Link } from 'react-router';

export function HostNav() {
  const { state } = useHost();
  const host = state.status === 'in' ? state.host : undefined;
  return (
    <>
      <Link to="/events" className="inline-flex min-h-11 items-center px-1 text-[15px] font-extrabold text-ink no-underline">My events</Link>
      {host && <Avatar name={host.name ?? host.email} label={`Signed in as ${host.name ?? host.email}`} />}
    </>
  );
}
