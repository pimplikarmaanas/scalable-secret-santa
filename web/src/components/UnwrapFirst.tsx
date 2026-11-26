import type { ReactNode } from 'react';
import { ButtonLink } from './Button';
import { GiftBox } from './Mascot';

/**
 * The night card on Santee, Messages and Video when this device hasn't unwrapped
 * the santee yet: the wrapped gift and a way back to unwrap it on the home
 * page. Each page says what unwrapping opens up there.
 */
export function UnwrapFirst({ children }: { children: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-3 rounded-[28px] border-2 border-night-border bg-night px-5 py-6 text-center text-[#F1F4FA]">
      <GiftBox className="h-[120px] w-auto" />
      <h1 className="m-0 font-head text-[24px] font-semibold">Unwrap your Secret Santee first</h1>
      <p className="m-0 max-w-[30ch] text-[15px] leading-[1.45] text-[#C9D1E3]">{children}</p>
      <ButtonLink to="/me" icon="gift" className="min-h-14 w-full text-[18px]">Go unwrap it</ButtonLink>
    </div>
  );
}
