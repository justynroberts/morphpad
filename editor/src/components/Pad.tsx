import type { CSSProperties } from "react";
import { CaretLeft, CaretRight, Plus, SquaresFour } from "@phosphor-icons/react";
import type { Key, Meta } from "../types";

/** Ink for a custom fill, picked the way the firmware picks it. */
function inkFor(hex: string): string {
  const n = parseInt(hex.slice(1), 16);
  const lum = (((n >> 16) & 255) * 299 + ((n >> 8) & 255) * 587 + (n & 255) * 114) / 1000;
  return lum > 150 ? "#0b0c0f" : "#ffffff";
}

function tileStyle(k: Key): CSSProperties {
  if (k.color) return { background: k.color, color: inkFor(k.color) };
  switch (k.tone) {
    case "accent": return { background: "var(--pad-accent)", color: "var(--pad-on-accent)" };
    case "warn": return { background: "var(--pad-warn)", color: "var(--pad-on-warn)" };
    case "dim": return { background: "var(--pad-tile-dim)", color: "var(--pad-dim)" };
    default: return { background: "var(--pad-tile)", color: "var(--pad-text)" };
  }
}

interface Props {
  meta: Meta;
  name: string;
  keys: (Key | null)[];
  selected: number;
  onSelect: (i: number) => void;
  onAdd: () => void;
  onMove: (from: number, to: number) => void;
}

/**
 * The layout drawn as the pad draws it: one screen per page, side by side.
 * What you see here is what lands on the device, so there is nothing to
 * imagine between editing and using.
 */
export function PadStrip({ meta, name, keys, selected, onSelect, onAdd, onMove }: Props) {
  const per = meta.cols * meta.rows;
  const pages = Math.max(1, Math.ceil((keys.length + (keys.length < meta.maxKeys ? 1 : 0)) / per));
  return (
    <ol className="flex gap-4 overflow-x-auto pb-3" data-pad={meta.theme} aria-label={`Pages of ${name}`}>
      {Array.from({ length: pages }, (_, p) => (
        <li
          key={p}
          aria-label={`Page ${p + 1} of ${pages}`}
          className="flex aspect-square w-[17.5rem] shrink-0 flex-col rounded-lg border border-line p-1.5"
          style={{ background: "var(--pad-bg)" }}
        >
          <header className="flex h-6 items-center justify-between px-2 text-[0.625rem] uppercase" style={{ color: "var(--pad-dim)" }}>
            <span className="truncate">{name}</span>
            <span className="tabular-nums">{p + 1}/{pages}</span>
          </header>
          <div className="grid flex-1 gap-1.5" style={{ gridTemplateColumns: `repeat(${meta.cols}, minmax(0, 1fr))`, gridTemplateRows: `repeat(${meta.rows}, minmax(0, 1fr))` }}>
            {Array.from({ length: per }, (_, slot) => {
              const i = p * per + slot;
              const k = keys[i];
              if (i === keys.length && keys.length < meta.maxKeys) {
                return (
                  <button key={i} type="button" onClick={onAdd} className="flex items-center justify-center gap-1 rounded-sm border border-dashed text-xs font-semibold" style={{ borderColor: "var(--pad-line)", color: "var(--pad-dim)" }}>
                    <Plus size={16} aria-hidden /> Add tile
                  </button>
                );
              }
              if (!k) return <div key={i} />;
              return (
                <button
                  key={i}
                  type="button"
                  draggable
                  onDragStart={(e) => e.dataTransfer.setData("text/plain", String(i))}
                  onDragOver={(e) => e.preventDefault()}
                  onDrop={(e) => { e.preventDefault(); const from = Number(e.dataTransfer.getData("text/plain")); if (!Number.isNaN(from) && from !== i) onMove(from, i); }}
                  onClick={() => onSelect(i)}
                  aria-pressed={selected === i}
                  aria-label={`Tile ${i + 1}: ${k.label}`}
                  className="relative flex min-w-0 flex-col justify-between rounded-sm p-2 text-left"
                  style={{ ...tileStyle(k), outline: selected === i ? "2px solid var(--color-accent)" : undefined, outlineOffset: 2 }}
                >
                  <span className="flex items-start justify-between gap-1">
                    {k.icon ? <span className="pad-icon h-9 w-9 shrink-0" style={{ "--icon": `url("/icons/${k.icon}.png")` } as CSSProperties} aria-hidden /> : <span className="h-9 w-9" />}
                    <span className="truncate text-[0.625rem] leading-tight opacity-90">{k.sub}</span>
                  </span>
                  <span className="truncate text-[0.9375rem] font-bold leading-tight">{k.label || "untitled"}</span>
                  {k.hold != null && <span aria-hidden className="absolute bottom-0 right-0 h-0 w-0 rounded-br-sm border-b-[9px] border-l-[9px] border-b-current border-l-transparent" />}
                </button>
              );
            })}
          </div>
          <footer className="mt-1.5 grid h-9 grid-cols-3 gap-1.5" aria-hidden style={{ color: "var(--pad-text)" }}>
            {[CaretLeft, SquaresFour, CaretRight].map((Icon, n) => (
              <span key={n} className="flex items-center justify-center rounded-sm" style={{ background: "var(--pad-tile)" }}>
                <Icon size={16} weight="fill" />
              </span>
            ))}
          </footer>
        </li>
      ))}
    </ol>
  );
}
