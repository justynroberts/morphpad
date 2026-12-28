import { useMemo, useState, type CSSProperties } from "react";
import * as Popover from "@radix-ui/react-popover";
import { CaretDown, MagnifyingGlass } from "@phosphor-icons/react";

interface Props {
  icons: string[];
  value: string;
  onChange: (name: string) => void;
}

export function IconPicker({ icons, value, onChange }: Props) {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const shown = useMemo(() => icons.filter((n) => n.includes(q.trim().toLowerCase())), [icons, q]);
  const mask = (n: string) => ({ "--icon": `url("/icons/${n}.png")` }) as CSSProperties;
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger className="field flex items-center gap-2 text-left" aria-label={`Icon: ${value || "none"}. Change icon`}>
        {value ? <span className="pad-icon h-5 w-5 shrink-0" style={mask(value)} aria-hidden /> : <span className="h-5 w-5 shrink-0 rounded-sm border border-dashed border-line" aria-hidden />}
        <span className="min-w-0 flex-1 truncate">{value || "No icon"}</span>
        <CaretDown size={16} aria-hidden className="text-muted" />
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content align="start" sideOffset={6} className="z-20 w-[19.5rem] rounded border border-line bg-surface p-2 shadow-[0_8px_24px_-12px_var(--color-text)]">
          <label className="relative mb-2 block">
            <span className="sr-only">Search icons</span>
            <MagnifyingGlass size={16} aria-hidden className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-muted" />
            <input autoFocus className="field pl-8" placeholder="Search, e.g. git or play" value={q} onChange={(e) => setQ(e.target.value)} />
          </label>
          {shown.length === 0 ? (
            <p className="px-1 py-4 text-sm text-muted">No icon matches that. Any transparent PNG dropped into the icons folder shows up here.</p>
          ) : (
            <div className="grid max-h-64 grid-cols-7 gap-1 overflow-y-auto" role="listbox" aria-label="Icons">
              <button type="button" role="option" aria-selected={!value} onClick={() => { onChange(""); setOpen(false); }} className="flex h-9 items-center justify-center rounded-sm border border-dashed border-line text-xs text-muted" title="No icon">
                none
              </button>
              {shown.map((n) => (
                <button
                  key={n}
                  type="button"
                  role="option"
                  aria-selected={n === value}
                  title={n}
                  aria-label={n}
                  onClick={() => { onChange(n); setOpen(false); }}
                  className="flex h-9 items-center justify-center rounded-sm text-text hover:bg-raised aria-selected:bg-accent-soft"
                >
                  <span className="pad-icon h-5 w-5" style={mask(n)} aria-hidden />
                </button>
              ))}
            </div>
          )}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
