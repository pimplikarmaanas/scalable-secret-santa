import type { ReactNode } from 'react';
import type { WishItem } from '../api/types';
import { cn } from '../lib/cn';
import { overBudget, storeName } from '../lib/format';
import { Chip } from './Feedback';
import { Icon } from './Icon';

const tiles = ['bg-pine-soft text-pine', 'bg-gold-soft text-gold-text', 'bg-primary-soft text-primary-text'];

export function WishCard({ item, index, budget, actions }: {
  item: WishItem;
  index: number;
  budget?: string;
  actions?: ReactNode;
}) {
  const store = storeName(item.url);
  return (
    <li className="flex flex-col gap-3 rounded-card border-2 border-card-border bg-surface p-4">
      <div className="flex items-start gap-3.5">
        <div className={cn('relative flex size-16 shrink-0 items-center justify-center rounded-2xl', tiles[index % tiles.length])}>
          <Icon name="gift" size={30} strokeWidth={1.8} />
          <span className="absolute -top-2 -left-2 flex size-7 items-center justify-center rounded-full bg-ink text-[14px] font-extrabold text-surface">
            {index + 1}
          </span>
        </div>
        <div className="flex min-w-0 flex-col gap-0.5">
          <span className="font-head text-[18px] leading-tight font-semibold break-words">{item.title}</span>
          {store && <span className="text-[14px] font-bold text-muted">{store}</span>}
          {item.price && (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[15px] font-extrabold">{item.price}</span>
              {overBudget(item.price, budget) && <Chip tone="gold">Over budget</Chip>}
            </div>
          )}
        </div>
      </div>
      {item.note && <p className="m-0 font-hand text-[21px] leading-tight text-primary-text break-words">“{item.note}”</p>}
      {(item.url || actions) && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          {item.url ? (
            <a href={item.url} target="_blank" rel="noopener noreferrer"
              className="inline-flex min-h-11 items-center gap-1.5 text-[15px] font-extrabold text-ink underline">
              <Icon name="external" size={16} />{store ? `Open on ${store}` : 'Open link'}
            </a>
          ) : <span />}
          {actions}
        </div>
      )}
    </li>
  );
}