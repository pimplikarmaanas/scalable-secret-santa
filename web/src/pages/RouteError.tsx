import { useEffect } from 'react';
import { useLocation, useRouteError } from 'react-router';
import { Button, ButtonLink } from '../components/Button';
import { PigeonNapping } from '../components/Mascot';

const RELOAD_KEY = 'flockmas.reloadedFor';

// A tab opened before a deploy asks for files the deploy replaced; one reload fixes it.
function isStaleBuild(error: unknown): boolean {
  const msg = error instanceof Error ? error.message : String(error);
  return /dynamically imported module|Importing a module script failed|error loading dynamically imported module|Failed to fetch/i.test(msg);
}

export default function RouteError() {
  const error = useRouteError();
  const { pathname } = useLocation();
  const stale = isStaleBuild(error);
  const alreadyTried = sessionStorage.getItem(RELOAD_KEY) === pathname;

  useEffect(() => {
    if (stale && !alreadyTried) {
      sessionStorage.setItem(RELOAD_KEY, pathname);
      window.location.reload();
    }
  }, [stale, alreadyTried, pathname]);

  if (stale && !alreadyTried) return null;
  return (
    <div className="paper flex min-h-screen flex-col items-center justify-center gap-4 px-6 text-center">
      <PigeonNapping size={150} label="The pigeon napping on a gift" />
      <h1 className="m-0 font-head text-[30px] font-semibold">{stale ? 'Flockmas was just updated' : 'Something went wrong'}</h1>
      <p className="m-0 max-w-[420px] text-[16px] leading-normal text-muted">
        {stale ? 'Reload the page to get the latest version.' : 'Reload the page to try again. If it keeps happening, check your connection.'}
      </p>
      <div className="flex flex-wrap justify-center gap-3">
        <Button icon="refresh" onClick={() => { sessionStorage.removeItem(RELOAD_KEY); window.location.reload(); }}>Reload</Button>
        <ButtonLink to="/" variant="secondary">Flockmas home</ButtonLink>
      </div>
    </div>
  );
}
