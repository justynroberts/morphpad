import { useId, useState, type KeyboardEvent } from "react";
import { ArrowDown, ArrowUp, Plus, Trash } from "@phosphor-icons/react";
import type { Meta, Step } from "../types";

// The actions that edit as one line of text. Anything else (if, repeat,
// wait_for) is shown as JSON, so nothing written by hand is out of reach.
const KINDS: Record<string, { name: string; hint: string; mono?: boolean; area?: boolean }> = {
  keys: { name: "Press shortcut", hint: "Click here, then press the shortcut", mono: true },
  type: { name: "Type text", hint: "Text to type. A new line presses Return", area: true },
  shell: { name: "Run shell command", hint: "git status", mono: true, area: true },
  open: { name: "Open app", hint: "Calendar" },
  url: { name: "Open link", hint: "https://" },
  goto: { name: "Switch layout", hint: "Layout name, or auto" },
  ai: { name: "Ask a model", hint: "Prompt. Use {{selection}} for the selected text", area: true },
  ask: { name: "Ask on the pad", hint: "Question shown on the pad" },
  paste: { name: "Paste text", hint: "{{answer}}", area: true },
  copy: { name: "Copy to clipboard", hint: "{{answer}}", area: true },
  notify: { name: "Show notification", hint: "Message" },
  wait: { name: "Wait", hint: "Milliseconds" },
  applescript: { name: "Run AppleScript", hint: 'tell application "Music" to playpause', mono: true, area: true },
  shortcut: { name: "Run Shortcut", hint: "Name of a macOS Shortcut" },
  stop: { name: "Stop here", hint: "Reason, for the log" },
};
const SAVES_OUTPUT = new Set(["shell", "applescript", "ai", "ask"]);
const kindOf = (s: Step) => Object.keys(KINDS).find((k) => s[k] !== undefined && s[k] !== "") ?? (Object.keys(s).length ? "" : "keys");

const CODES: Record<string, string> = {
  Enter: "return", Escape: "escape", Backspace: "backspace", Tab: "tab", Space: "space", Delete: "forwarddelete",
  ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down", Home: "home", End: "end", PageUp: "pageup", PageDown: "pagedown",
  Minus: "-", Equal: "=", BracketLeft: "[", BracketRight: "]", Backslash: "\\", Semicolon: ";", Quote: "'", Comma: ",", Period: ".", Slash: "/", Backquote: "`",
};

/** Turns a key press into the combo syntax the daemon reads, by physical key so layouts don't matter. */
export function comboFromEvent(e: Pick<KeyboardEvent, "code" | "ctrlKey" | "altKey" | "metaKey" | "shiftKey">): string | null {
  let key = CODES[e.code];
  if (!key && /^Key[A-Z]$/.test(e.code)) key = e.code.slice(3).toLowerCase();
  if (!key && /^Digit\d$/.test(e.code)) key = e.code.slice(5);
  if (!key && /^F([1-9]|1[0-2])$/.test(e.code)) key = e.code.toLowerCase();
  if (!key) return null;
  return [e.ctrlKey && "ctrl", e.altKey && "alt", e.metaKey && "cmd", e.shiftKey && "shift", key].filter(Boolean).join("+");
}

interface Props {
  title: string;
  hint: string;
  steps: Step[];
  meta: Meta;
  onChange: (steps: Step[]) => void;
}

export function StepList({ title, hint, steps, meta, onChange }: Props) {
  const id = useId();
  const set = (i: number, s: Step) => onChange(steps.map((x, n) => (n === i ? s : x)));
  const move = (i: number, d: number) => { const a = [...steps]; [a[i], a[i + d]] = [a[i + d], a[i]]; onChange(a); };
  return (
    <fieldset className="min-w-0">
      <legend className="text-sm font-bold">{title}</legend>
      <p className="mb-2 text-xs text-muted">{hint}</p>
      {steps.length === 0 && <p className="mb-2 rounded-sm border border-dashed border-line px-3 py-2 text-sm text-muted">Nothing happens yet. Add a step.</p>}
      <ol className="space-y-2">
        {steps.map((s, i) => (
          <li key={i} className="rounded-sm border border-line bg-surface p-2">
            <StepRow id={`${id}-${i}`} n={i + 1} step={s} meta={meta} onChange={(x) => set(i, x)} />
            <div className="mt-1.5 flex justify-end gap-1">
              <button type="button" className="btn btn-quiet min-h-[1.75rem] px-2" disabled={i === 0} onClick={() => move(i, -1)} aria-label={`Move step ${i + 1} up`}><ArrowUp size={16} aria-hidden /></button>
              <button type="button" className="btn btn-quiet min-h-[1.75rem] px-2" disabled={i === steps.length - 1} onClick={() => move(i, 1)} aria-label={`Move step ${i + 1} down`}><ArrowDown size={16} aria-hidden /></button>
              <button type="button" className="btn btn-quiet min-h-[1.75rem] px-2" onClick={() => onChange(steps.filter((_, n) => n !== i))} aria-label={`Remove step ${i + 1}`}><Trash size={16} aria-hidden /></button>
            </div>
          </li>
        ))}
      </ol>
      <button type="button" className="btn mt-2" onClick={() => onChange([...steps, { keys: "" }])}><Plus size={16} aria-hidden /> Add step</button>
    </fieldset>
  );
}

function StepRow({ id, n, step, meta, onChange }: { id: string; n: number; step: Step; meta: Meta; onChange: (s: Step) => void }) {
  const kind = kindOf(step);
  const [raw, setRaw] = useState<string | null>(null);
  const [rawError, setRawError] = useState("");

  if (kind === "") {
    // An if, repeat or wait_for: edited as JSON, checked as you leave the field.
    const text = raw ?? JSON.stringify(step, null, 2);
    return (
      <div>
        <label className="label" htmlFor={id}>Step {n}: advanced, as JSON</label>
        <textarea
          id={id} className="field font-mono text-xs" rows={Math.min(12, text.split("\n").length + 1)} value={text} spellCheck={false}
          aria-invalid={rawError !== ""} aria-describedby={rawError ? `${id}-err` : undefined}
          onChange={(e) => setRaw(e.target.value)}
          onBlur={() => { if (raw == null) return; try { onChange(JSON.parse(raw)); setRaw(null); setRawError(""); } catch { setRawError("That isn't valid JSON yet. Fix it and click away again, or it won't be saved."); } }}
        />
        {rawError && <p id={`${id}-err`} className="mt-1 text-xs text-danger">{rawError}</p>}
      </div>
    );
  }

  const k = KINDS[kind];
  const value = String(step[kind] ?? "");
  const setValue = (v: string) => onChange({ ...step, [kind]: kind === "wait" ? Number(v) || 0 : v });
  const changeKind = (to: string) => {
    if (to === "advanced") return onChange({ if: "{{selection}}", then: [], else: [] });
    const { [kind]: _old, choices: _c, ...rest } = step;
    onChange({ ...rest, [to]: to === "wait" ? 250 : "", ...(to === "ask" ? { choices: ["yes", "no"] } : {}) });
  };
  const common = { id: `${id}-v`, className: `field ${k.mono ? "font-mono text-xs" : ""}`, placeholder: k.hint, value, "aria-label": `${k.name}, step ${n}` };

  return (
    <div className="grid gap-2 sm:grid-cols-[10.5rem_minmax(0,1fr)]">
      <div>
        <label className="sr-only" htmlFor={id}>Action for step {n}</label>
        <select id={id} className="field" value={kind} onChange={(e) => changeKind(e.target.value)}>
          {Object.entries(KINDS).map(([key, v]) => <option key={key} value={key}>{v.name}</option>)}
          <option value="advanced">If, repeat, wait for (JSON)</option>
        </select>
      </div>
      <div className="min-w-0 space-y-2">
        {kind === "keys" ? (
          <input {...common} readOnly onKeyDown={(e) => { if (e.key === "Tab") return; e.preventDefault(); const c = comboFromEvent(e); if (c) setValue(c); }} />
        ) : kind === "goto" ? (
          <select {...common} onChange={(e) => setValue(e.target.value)}>
            <option value="">Choose a layout</option>
            <option value="auto">auto (follow focus again)</option>
            {meta.layouts.map((l) => <option key={l} value={l}>{l}</option>)}
          </select>
        ) : kind === "wait" ? (
          <input {...common} type="number" min={0} step={50} onChange={(e) => setValue(e.target.value)} />
        ) : k.area ? (
          <textarea {...common} rows={Math.min(6, Math.max(1, value.split("\n").length))} spellCheck={kind !== "shell" && kind !== "applescript"} onChange={(e) => setValue(e.target.value)} />
        ) : (
          <input {...common} onChange={(e) => setValue(e.target.value)} />
        )}
        {kind === "ask" && (
          <div>
            <label className="label" htmlFor={`${id}-c`}>Choices, separated by commas</label>
            <input id={`${id}-c`} className="field" value={((step.choices as string[]) ?? []).join(", ")} onChange={(e) => onChange({ ...step, choices: e.target.value.split(",").map((c) => c.trim()).filter(Boolean) })} />
          </div>
        )}
        {kind === "ai" && meta.providers.length > 1 && (
          <div>
            <label className="label" htmlFor={`${id}-w`}>Model provider</label>
            <select id={`${id}-w`} className="field" value={String(step.with ?? "")} onChange={(e) => { const { with: _w, ...rest } = step; onChange(e.target.value ? { ...rest, with: e.target.value } : rest); }}>
              <option value="">Default</option>
              {meta.providers.map((p) => <option key={p} value={p}>{p}</option>)}
            </select>
          </div>
        )}
        {SAVES_OUTPUT.has(kind) && (
          <div>
            <label className="label" htmlFor={`${id}-as`}>Keep the result as a variable (optional)</label>
            <input id={`${id}-as`} className="field font-mono text-xs" placeholder="answer, then use {{answer}} in later steps" value={String(step.as ?? "")} onChange={(e) => { const { as: _a, ...rest } = step; onChange(e.target.value ? { ...rest, as: e.target.value.replace(/[^a-zA-Z0-9_]/g, "") } : rest); }} />
          </div>
        )}
      </div>
    </div>
  );
}
