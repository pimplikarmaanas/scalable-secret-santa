import { Button } from './Button';
import { Loading, Notice } from './Feedback';
import { errorText } from './Toast';

/** A failed load with "Try again"; shows Loading while the retry runs. */
export function LoadFailed({ error, retry, retrying = false }: { error: unknown; retry: () => void; retrying?: boolean }) {
  if (retrying) return <Loading />;
  return (
    <div className="flex flex-col items-start gap-3">
      <Notice tone="red">{errorText(error).title} {errorText(error).detail}</Notice>
      <Button variant="secondary" size="sm" icon="refresh" onClick={retry}>Try again</Button>
    </div>
  );
}
