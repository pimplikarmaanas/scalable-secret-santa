// Stand-in for a screen that hasn't been built yet.
export function Placeholder({ title, design }: { title: string; design: string }) {
  return (
    <main className="paper min-h-screen px-6 py-12">
      <div className="mx-auto flex max-w-[520px] flex-col gap-2 rounded-card border-2 border-card-border bg-surface p-6">
        <span className="font-hand text-[28px] leading-none font-bold text-primary-text">coming soon</span>
        <h1 className="m-0 font-head text-[clamp(32px,5vw,44px)] leading-[1.05] font-semibold">{title}</h1>
        <p className="m-0 text-muted">Design: {design}</p>
      </div>
    </main>
  );
}
