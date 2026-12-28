import { useEffect, useState } from "react";
import * as ToggleGroup from "@radix-ui/react-toggle-group";

type Theme = "light" | "dark" | "auto";

function apply(t: Theme) {
  const dark = t === "dark" || (t === "auto" && matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.dataset.theme = dark ? "dark" : "light";
}

/** A labelled three-way switch: the choice is words, not a sun and a moon. */
export function ThemeToggle() {
  const [theme, setTheme] = useState<Theme>(() => (localStorage.getItem("morphpad-theme") as Theme) || "auto");
  useEffect(() => {
    if (new URLSearchParams(location.search).get("theme")) return; // a forced theme in the URL wins
    apply(theme);
    localStorage.setItem("morphpad-theme", theme);
    const mq = matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => theme === "auto" && apply("auto");
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [theme]);
  return (
    <ToggleGroup.Root
      type="single"
      value={theme}
      onValueChange={(v) => v && setTheme(v as Theme)}
      aria-label="Editor theme"
      className="inline-flex rounded-sm border border-line bg-surface p-0.5"
    >
      {(["light", "dark", "auto"] as const).map((t) => (
        <ToggleGroup.Item
          key={t}
          value={t}
          className="min-h-[1.75rem] rounded-sm px-2.5 text-xs font-semibold capitalize text-muted data-[state=on]:bg-raised data-[state=on]:text-text"
        >
          {t}
        </ToggleGroup.Item>
      ))}
    </ToggleGroup.Root>
  );
}
