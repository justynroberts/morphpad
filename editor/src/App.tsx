import { useCallback, useEffect, useMemo, useState } from "react";
import { AppWindow, Browser, FloppyDisk, Folder, House, Trash, Warning } from "@phosphor-icons/react";
import { api } from "./api";
import type { Key, Layout, LayoutInfo, Meta } from "./types";
import { ThemeToggle } from "./components/ThemeToggle";
import { PadStrip } from "./components/Pad";
import { Inspector } from "./components/Inspector";
import { NewLayout } from "./components/NewLayout";

const KIND_ICON = { default: House, app: AppWindow, window: AppWindow, web: Browser, folder: Folder } as const;

export function App() {
  const [meta, setMeta] = useState<Meta | null>(null);
  const [icons, setIcons] = useState<string[]>([]);
  const [list, setList] = useState<LayoutInfo[] | null>(null);
  const [file, setFile] = useState("");
  const [layout, setLayout] = useState<Layout | null>(null);
  const [scope, setScope] = useState(-1); // -1 the layout itself, otherwise one of its contexts
  const [selected, setSelected] = useState(0);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");
  const [loadError, setLoadError] = useState("");

  const refresh = useCallback(async () => {
    const [m, l] = await Promise.all([api.meta(), api.list()]);
    setMeta(m);
    setList(l);
    return l;
  }, []);

  useEffect(() => {
    api.icons().then(setIcons).catch(() => setIcons([]));
    refresh().then((l) => l[0] && setFile((f) => f || l[0].file)).catch((e) => setLoadError(String(e.message ?? e)));
  }, [refresh]);

  useEffect(() => {
    if (!file) return;
    setLayout(null);
    setError("");
    api.get(file).then((l) => { setLayout(l); setScope(-1); setSelected(0); setDirty(false); setSaved(false); }).catch((e) => setError(String(e.message ?? e)));
  }, [file]);

  // Leaving with unsaved edits asks first.
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => { if (dirty) e.preventDefault(); };
    addEventListener("beforeunload", warn);
    return () => removeEventListener("beforeunload", warn);
  }, [dirty]);

  const keys = useMemo(() => (layout ? (scope < 0 ? layout.keys : (layout.contexts?.[scope]?.keys ?? [])) : []), [layout, scope]);
  const setKeys = (next: (Key | null)[]) => {
    if (!layout) return;
    setDirty(true);
    setSaved(false);
    if (scope < 0) setLayout({ ...layout, keys: next });
    else setLayout({ ...layout, contexts: layout.contexts!.map((c, i) => (i === scope ? { ...c, keys: next } : c)) });
  };
  const move = (from: number, to: number) => {
    if (to < 0 || to >= keys.length) return;
    const a = [...keys];
    const [k] = a.splice(from, 1);
    a.splice(to, 0, k);
    setKeys(a);
    setSelected(to);
  };
  const pick = (f: string) => {
    if (f === file) return;
    if (dirty && !confirm("This layout has changes that aren't saved. Leave it anyway?")) return;
    setFile(f);
  };
  const save = async () => {
    if (!layout) return;
    setSaving(true);
    setError("");
    try { await api.save(file, layout); setDirty(false); setSaved(true); await refresh(); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
    finally { setSaving(false); }
  };
  const remove = async () => {
    if (!confirm(`Delete the layout file ${file}? This can't be undone from here.`)) return;
    try { await api.remove(file); setDirty(false); const l = await refresh(); setFile(l[0]?.file ?? ""); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
  };

  if (loadError) {
    return (
      <main className="mx-auto max-w-xl p-8">
        <h1 className="text-xl font-bold">The editor can't reach the daemon</h1>
        <p className="mt-2 text-muted">Start morphpad and reload this page. The daemon said: {loadError}</p>
      </main>
    );
  }

  const info = list?.find((l) => l.file === file);
  const current = keys[selected];
  const scopeName = layout && scope >= 0 ? (layout.contexts?.[scope]?.name || layout.name) : layout?.name;

  return (
    <div className="grid min-h-[100dvh] md:grid-cols-[15.5rem_minmax(0,1fr)]">
      <nav aria-label="Layouts" className="border-b border-line bg-surface p-4 md:border-b-0 md:border-r">
        <div className="mb-5 flex items-baseline justify-between gap-2">
          <p className="text-lg font-bold tracking-tight">morphpad</p>
          <p className="text-xs text-muted">layout editor</p>
        </div>
        {list == null ? (
          <ul aria-busy className="space-y-1.5">{[62, 44, 70, 51, 58].map((w) => <li key={w} className="h-8 rounded-sm bg-raised" style={{ width: `${w}%` }} />)}</ul>
        ) : (
          <ul className="space-y-0.5">
            {list.map((l) => {
              const Icon = l.problem ? Warning : KIND_ICON[l.kind];
              return (
                <li key={l.file}>
                  <button type="button" onClick={() => pick(l.file)} aria-current={l.file === file ? "page" : undefined} className="flex min-h-[2.5rem] w-full items-center gap-2.5 rounded-sm px-2 text-left text-sm hover:bg-raised aria-[current=page]:bg-accent-soft aria-[current=page]:font-semibold">
                    <Icon size={20} aria-hidden className={l.problem ? "text-danger" : "text-muted"} />
                    <span className="min-w-0 flex-1 truncate">{l.name}</span>
                    <span className="text-xs tabular-nums text-muted" aria-label={`${l.keys} tiles`}>{l.keys}</span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
        <div className="mt-4">{meta && <NewLayout meta={meta} onCreate={async (l) => { const made = await api.create(l); await refresh(); setDirty(false); setFile(made.file); }} />}</div>
        <div className="mt-6"><ThemeToggle /></div>
      </nav>

      <main className="min-w-0 px-5 py-5 md:px-8">
        {!layout || !meta ? (
          error ? <p role="alert" className="text-danger">{error}</p> : <div aria-busy className="space-y-4"><div className="h-8 w-56 rounded-sm bg-raised" /><div className="h-64 w-[17.5rem] rounded-lg bg-raised" /></div>
        ) : (
          <>
            <header className="mb-5 flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
              <div className="min-w-0">
                <h1 className="text-xl font-bold tracking-tight">{layout.name}</h1>
                <p className="truncate font-mono text-xs text-muted">{info?.kind === "default" || info?.kind === "folder" ? info.match : `${info?.kind}: ${info?.match ?? ""}`}</p>
              </div>
              <div className="flex items-center gap-2">
                {!layout.default && <button type="button" className="btn btn-quiet" onClick={remove}><Trash size={16} aria-hidden /> Delete layout</button>}
                <button type="button" className="btn btn-primary" onClick={save} disabled={saving || !dirty}>
                  <FloppyDisk size={16} aria-hidden /> {saving ? "Saving layout" : saved && !dirty ? "Layout saved" : "Save layout"}
                </button>
              </div>
            </header>
            {error && <p role="alert" className="mb-4 rounded-sm border border-danger px-3 py-2 text-sm text-danger">Not saved. {error}</p>}

            {(layout.contexts?.length ?? 0) > 0 && (
              <div role="tablist" aria-label="Variants of this layout" className="mb-4 flex flex-wrap gap-1">
                {[{ name: "Base", i: -1 }, ...layout.contexts!.map((c, i) => ({ name: c.name || c.title || c.url || `Variant ${i + 1}`, i }))].map((t) => (
                  <button key={t.i} role="tab" type="button" aria-selected={scope === t.i} onClick={() => { setScope(t.i); setSelected(0); }} className="min-h-[2rem] rounded-sm border border-line px-3 text-sm text-muted aria-selected:border-accent aria-selected:bg-accent-soft aria-selected:font-semibold aria-selected:text-text">
                    {t.name}
                  </button>
                ))}
              </div>
            )}

            <PadStrip meta={meta} name={scopeName ?? ""} keys={keys} selected={selected} onSelect={setSelected} onMove={move}
              onAdd={() => { setKeys([...keys, { label: "new", icon: "command", do: [{ keys: "" }] }]); setSelected(keys.length); }} />

            <div className="mt-6 border-t border-line pt-6">
              {current ? (
                <Inspector k={current} index={selected} count={keys.length} icons={icons} meta={meta}
                  onChange={(k) => setKeys(keys.map((x, i) => (i === selected ? k : x)))}
                  onMove={(d) => move(selected, selected + d)}
                  onRemove={() => { setKeys(keys.filter((_, i) => i !== selected)); setSelected(Math.max(0, selected - 1)); }} />
              ) : (
                <p className="max-w-prose text-muted">{keys.length === 0 ? "This layout has no tiles yet. Use Add tile on the pad above to make the first one." : "Choose a tile on the pad above to edit it."}</p>
              )}
            </div>
            <p className="mt-10 max-w-prose text-xs text-muted">Saving rewrites the layout file, so comments in it are dropped. The daemon checks every save and refuses one it couldn't run, and the pad picks up a good one within a second.</p>
          </>
        )}
      </main>
    </div>
  );
}
