import { useId } from "react";
import * as Switch from "@radix-ui/react-switch";
import * as ToggleGroup from "@radix-ui/react-toggle-group";
import { ArrowLeft, ArrowRight, Trash } from "@phosphor-icons/react";
import { asSteps, type Key, type Meta } from "../types";
import { IconPicker } from "./IconPicker";
import { StepList } from "./StepList";

const TONES = [
  { value: "", name: "Plain" },
  { value: "accent", name: "Accent" },
  { value: "warn", name: "Warning" },
  { value: "dim", name: "Quiet" },
  { value: "custom", name: "Custom" },
] as const;

interface Props {
  k: Key;
  index: number;
  count: number;
  icons: string[];
  meta: Meta;
  onChange: (k: Key) => void;
  onMove: (d: number) => void;
  onRemove: () => void;
}

export function Inspector({ k, index, count, icons, meta, onChange, onMove, onRemove }: Props) {
  const id = useId();
  const look = k.color ? "custom" : (k.tone ?? "");
  const setLook = (v: string) => {
    const { color: _c, tone: _t, ...rest } = k;
    if (v === "custom") onChange({ ...rest, color: k.color ?? "#1F6FEB" });
    else onChange(v ? { ...rest, tone: v as Key["tone"] } : rest);
  };
  const setHold = (steps: ReturnType<typeof asSteps>) => {
    const { hold: _h, ...rest } = k;
    onChange(steps.length ? { ...rest, hold: steps } : rest);
  };
  return (
    <div className="grid gap-x-10 gap-y-8 lg:grid-cols-[19rem_minmax(0,1fr)]">
      <section aria-labelledby={`${id}-look`} className="min-w-0 space-y-4">
        <div className="flex items-baseline justify-between">
          <h2 id={`${id}-look`} className="text-lg font-bold">Tile {index + 1}</h2>
          <div className="flex gap-1">
            <button type="button" className="btn btn-quiet px-2" disabled={index === 0} onClick={() => onMove(-1)} aria-label="Move tile earlier"><ArrowLeft size={16} aria-hidden /></button>
            <button type="button" className="btn btn-quiet px-2" disabled={index === count - 1} onClick={() => onMove(1)} aria-label="Move tile later"><ArrowRight size={16} aria-hidden /></button>
            <button type="button" className="btn btn-quiet px-2" onClick={onRemove} aria-label="Remove tile"><Trash size={16} aria-hidden /></button>
          </div>
        </div>
        <div>
          <label className="label" htmlFor={`${id}-label`}>Label</label>
          <input id={`${id}-label`} className="field" maxLength={19} value={k.label} onChange={(e) => onChange({ ...k, label: e.target.value })} aria-describedby={`${id}-label-help`} />
          <p id={`${id}-label-help`} className="mt-1 text-xs text-muted">Up to 19 characters. The pad shows plain ASCII only.</p>
        </div>
        <div>
          <label className="label" htmlFor={`${id}-sub`}>Hint, top right of the tile</label>
          <input id={`${id}-sub`} className="field" maxLength={19} value={k.sub ?? ""} onChange={(e) => onChange({ ...k, sub: e.target.value })} />
        </div>
        <div>
          <span className="label" id={`${id}-icon`}>Icon</span>
          <IconPicker icons={icons} value={k.icon ?? ""} onChange={(icon) => onChange({ ...k, icon })} />
        </div>
        <div>
          <span className="label" id={`${id}-fill`}>Fill</span>
          <ToggleGroup.Root type="single" value={look} onValueChange={(v) => v !== undefined && v !== look && setLook(v)} aria-labelledby={`${id}-fill`} className="flex flex-wrap gap-1">
            {TONES.map((t) => (
              <ToggleGroup.Item key={t.value} value={t.value} className="min-h-[2rem] rounded-sm border border-line bg-surface px-2.5 text-xs font-semibold text-muted data-[state=on]:border-accent data-[state=on]:bg-accent-soft data-[state=on]:text-text">
                {t.name}
              </ToggleGroup.Item>
            ))}
          </ToggleGroup.Root>
          {k.color && (
            <div className="mt-2 flex items-center gap-2">
              <input type="color" aria-label="Custom fill colour" className="h-9 w-12 rounded-sm border border-line bg-surface p-0.5" value={k.color} onChange={(e) => onChange({ ...k, color: e.target.value.toUpperCase() })} />
              <span className="font-mono text-xs text-muted">{k.color}</span>
            </div>
          )}
        </div>
        <div className="flex items-start gap-3">
          <Switch.Root id={`${id}-confirm`} checked={k.confirm ?? false} onCheckedChange={(v) => { const { confirm: _c, ...rest } = k; onChange(v ? { ...rest, confirm: true } : rest); }} className="relative mt-0.5 h-5 w-9 shrink-0 rounded-full border border-line bg-raised data-[state=checked]:border-accent data-[state=checked]:bg-accent">
            <Switch.Thumb className="block h-3.5 w-3.5 translate-x-0.5 rounded-full bg-muted transition-transform duration-150 ease-out data-[state=checked]:translate-x-[1.1rem] data-[state=checked]:bg-accent-text" />
          </Switch.Root>
          <label htmlFor={`${id}-confirm`} className="text-sm">
            Ask before running
            <span className="block text-xs text-muted">The tile says "sure?" and waits three seconds for a second tap.</span>
          </label>
        </div>
        {k.live && <p className="rounded-sm border border-line px-3 py-2 text-xs text-muted">This tile shows a live value. That part is edited in the layout file and is kept as it is when you save here.</p>}
      </section>
      <div className="min-w-0 space-y-8">
        <StepList title="When tapped" hint="Steps run in order on the Mac." steps={asSteps(k.do)} meta={meta} onChange={(steps) => onChange({ ...k, do: steps })} />
        <StepList title="When held" hint="Optional. With steps here, a tap fires on release so the pad can tell the two apart." steps={asSteps(k.hold)} meta={meta} onChange={setHold} />
      </div>
    </div>
  );
}
