import { useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { Plus } from "@phosphor-icons/react";
import type { Layout, Meta } from "../types";

type Kind = "front" | "bundle" | "web" | "folder";

export function NewLayout({ meta, onCreate }: { meta: Meta; onCreate: (l: Layout) => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [kind, setKind] = useState<Kind>(meta.focus.bundle ? "front" : "bundle");
  const [match, setMatch] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    const layout: Layout = { name: name.trim(), keys: [] };
    if (kind === "front") layout.bundle = meta.focus.bundle;
    if (kind === "bundle") layout.bundle = match.trim();
    if (kind === "web") layout.url = match.trim();
    if (!layout.name) return setError("Give the layout a name.");
    if ((kind === "bundle" || kind === "web") && !match.trim()) return setError(kind === "web" ? "Enter part of the address, like localhost:5173." : "Enter the app's bundle id, like com.apple.Notes.");
    setBusy(true);
    try { await onCreate(layout); setOpen(false); setName(""); setMatch(""); setError(""); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
    finally { setBusy(false); }
  };

  const kinds: { value: Kind; title: string; note: string; hidden?: boolean }[] = [
    { value: "front", title: `The app in front: ${meta.focus.app || meta.focus.bundle}`, note: meta.focus.bundle, hidden: !meta.focus.bundle },
    { value: "bundle", title: "Another app", note: "By bundle id. Run morphpad watch to see ids." },
    { value: "web", title: "A web app", note: "Matched by address, in any browser." },
    { value: "folder", title: "A folder", note: "Not tied to an app. Opened by a tile or the pad's menu." },
  ];

  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger className="btn w-full"><Plus size={16} aria-hidden /> New layout</Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-30 bg-text/40" />
        <Dialog.Content className="fixed left-1/2 top-[12vh] z-40 w-[min(30rem,calc(100vw-2rem))] -translate-x-1/2 rounded-lg border border-line bg-surface p-5">
          <Dialog.Title className="text-lg font-bold">New layout</Dialog.Title>
          <Dialog.Description className="mb-4 text-sm text-muted">A layout is the set of tiles the pad shows for one app, site or folder.</Dialog.Description>
          <form onSubmit={(e) => { e.preventDefault(); void submit(); }} className="space-y-4">
            <div>
              <label className="label" htmlFor="nl-name">Name</label>
              <input id="nl-name" className="field" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
            </div>
            <fieldset className="space-y-1.5">
              <legend className="label">Shown for</legend>
              {kinds.filter((k) => !k.hidden).map((k) => (
                <label key={k.value} className="flex cursor-pointer items-start gap-2.5 rounded-sm border border-line px-3 py-2 has-[:checked]:border-accent has-[:checked]:bg-accent-soft">
                  <input type="radio" name="nl-kind" className="mt-1 accent-[var(--color-accent)]" checked={kind === k.value} onChange={() => setKind(k.value)} />
                  <span className="min-w-0 text-sm font-semibold">{k.title}<span className="block truncate text-xs font-normal text-muted">{k.note}</span></span>
                </label>
              ))}
            </fieldset>
            {(kind === "bundle" || kind === "web") && (
              <div>
                <label className="label" htmlFor="nl-match">{kind === "web" ? "Address contains" : "Bundle id"}</label>
                <input id="nl-match" className="field font-mono text-xs" placeholder={kind === "web" ? "localhost:5173" : "com.apple.Notes"} value={match} onChange={(e) => setMatch(e.target.value)} />
              </div>
            )}
            {error && <p role="alert" className="text-sm text-danger">{error}</p>}
            <div className="flex justify-end gap-2">
              <Dialog.Close className="btn btn-quiet">Cancel</Dialog.Close>
              <button type="submit" className="btn btn-primary" disabled={busy}>{busy ? "Creating layout" : "Create layout"}</button>
            </div>
          </form>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
