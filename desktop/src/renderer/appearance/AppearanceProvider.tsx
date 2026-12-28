import { createContext, startTransition, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";

import type { Appearance, Theme } from "../../shared/appearance.ts";
import { bridge, type AppearanceBundle } from "../bridge.ts";
import { applyAppearance, CODE_FALLBACK, UI_FALLBACK, type FontStacks } from "../lib/apply-appearance.ts";
import { errorText } from "../lib/errors.ts";
import { listLocalFonts, registerFamily } from "../lib/font-loader.ts";
import { resolveStack } from "../lib/font-stack.ts";
import { groupFaces, strongerWeight, type Face } from "../lib/fonts.ts";
import { resetLook, saveDelay, switchTheme } from "../lib/theme-switch.ts";
import { useToast } from "../toast/ToastProvider.tsx";

/** Kararlı boş liste: efekt bağımlılığı her çizimde değişmesin. */
const NO_FACES: readonly Face[] = [];

/** Stilleri o an hesaplatır: tema renkleri animasyonsuz oturur (lib/theme-switch.ts). */
const settleStyles = (): void => void getComputedStyle(document.documentElement).color;
const nextTurn = (fn: () => void): void => void setTimeout(fn, 0);

export interface AppearanceApi {
  appearance: Appearance;
  defaults: Appearance;
  theme: Theme;
  /** Çerçeve cam mı; değilse (malzemesiz sistem) opak çizilir. */
  glassAvailable: boolean;
  families: ReadonlyMap<string, Face[]>;
  fontsListed: boolean;
  update: (patch: Partial<Appearance>) => void;
  reset: () => void;
}

const Ctx = createContext<AppearanceApi | null>(null);

export function AppearanceProvider({ initial, children }: { initial: AppearanceBundle; children: ReactNode }) {
  const toast = useToast();
  const [appearance, setAppearance] = useState(initial.appearance);
  const [families, setFamilies] = useState<ReadonlyMap<string, Face[]>>(new Map());
  const [fontsListed, setFontsListed] = useState(false);
  const [uiStack, setUiStack] = useState(UI_FALLBACK);
  const [codeStack, setCodeStack] = useState(CODE_FALLBACK);
  const latest = useRef(initial.appearance);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    void listLocalFonts().then((list) => {
      setFamilies(groupFaces(list));
      setFontsListed(list.length > 0);
    });
  }, []);

  const theme = appearance.theme;

  // İlk çizimden önce: açık temada koyu bir kare görünmesin. Sonraki
  // geçişlerde renkler animasyonsuz, tek seferde döner (lib/theme-switch.ts).
  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset.material = initial.material;
    switchTheme(root, theme, settleStyles, nextTurn);
  }, [initial.material, theme]);

  // Yedek Acrylic odak gidince griye düşer; tokens.css o durumda çerçeveyi opak yapar.
  useEffect(() => {
    const root = document.documentElement;
    root.dataset.focused = String(document.hasFocus());
    const onFocus = () => { root.dataset.focused = "true"; };
    const onBlur = () => { root.dataset.focused = "false"; };
    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("blur", onBlur);
    };
  }, []);

  const uiFaces = families.get(appearance.uiFont.family) ?? NO_FACES;
  const codeFaces = families.get(appearance.codeFont.family) ?? NO_FACES;
  const uiWeight = appearance.uiFont.weight;

  // Her takma ad kendi etkisinde kaydedilir: bir takma adı yalnız tek etki
  // çağırır, böylece canlı çağrının 0 dönmesi gerçek başarısızlıktır.
  useEffect(() => {
    let cancelled = false;
    void resolveStack("kadran-ui", uiFaces, UI_FALLBACK, registerFamily, () => cancelled).then((stack) => {
      if (stack !== null) setUiStack(stack);
    });
    return () => {
      cancelled = true;
    };
  }, [uiFaces]);

  useEffect(() => {
    let cancelled = false;
    void resolveStack("kadran-code", codeFaces, CODE_FALLBACK, registerFamily, () => cancelled).then((stack) => {
      if (stack !== null) setCodeStack(stack);
    });
    return () => {
      cancelled = true;
    };
  }, [codeFaces]);

  const stacks = useMemo<FontStacks>(
    () => ({ ui: uiStack, code: codeStack, strong: uiStack === UI_FALLBACK ? 600 : strongerWeight(uiFaces, uiWeight) }),
    [uiStack, codeStack, uiFaces, uiWeight],
  );

  useEffect(() => {
    applyAppearance(document.documentElement, appearance, stacks);
    document.documentElement.lang = appearance.language;
  }, [appearance, stacks]);

  const save = useCallback(
    (next: Appearance) => {
      void bridge.saveAppearance(next).catch((err: unknown) => toast("toast.save_failed", { error: errorText(err) }));
    },
    [toast],
  );

  const update = useCallback(
    (patch: Partial<Appearance>) => {
      const next: Appearance = { ...latest.current, ...patch };
      const delay = saveDelay(latest.current, next);
      const sameTheme = next.theme === latest.current.theme;
      latest.current = next;
      if (timer.current) clearTimeout(timer.current);
      timer.current = null;
      if (sameTheme) {
        // Bekletilmez: gizlenen ziyaretçi adresleri tıklandığı anda kalkmalı.
        setAppearance(next);
        if (delay > 0) timer.current = setTimeout(() => save(next), delay);
        else save(next);
        return;
      }
      // Tema: panel camdan geç dönüyordu, çünkü renkler ancak arayüzün tamamı
      // (191 yazı tipli liste dahil) yeniden çizilince değişiyordu. Sıra:
      // renkler hemen sayfaya, kayıt (pencerenin camı) hemen ana sürece,
      // arayüzün yeniden çizimi en sona ve tarayıcı yeni renkleri çizdikten sonra.
      switchTheme(document.documentElement, next.theme, settleStyles, nextTurn);
      save(next);
      startTransition(() => setAppearance(next));
    },
    [save],
  );

  const reset = useCallback(() => update(resetLook(initial.defaults, latest.current)), [update, initial.defaults]);

  const value = useMemo<AppearanceApi>(
    () => ({ appearance, defaults: initial.defaults, theme, glassAvailable: initial.material !== "none", families, fontsListed, update, reset }),
    [appearance, initial.defaults, theme, initial.material, families, fontsListed, update, reset],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useAppearance(): AppearanceApi {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("AppearanceProvider missing");
  return ctx;
}
