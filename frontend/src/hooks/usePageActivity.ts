"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";

/**
 * Tab visibility + idle (default 10 min without pointer/keyboard).
 * Used so live 2 s sampling only runs while someone is actually looking.
 */
export function usePageActivity(idleMs = 600_000): {
  visible: boolean;
  idle: boolean;
  resume: () => void;
} {
  const [visible, setVisible] = useState(true);
  const [idle, setIdle] = useState(false);
  const idleTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const lastMark = useRef(0);

  // Effect events: always see latest idleMs, stable identity for listeners.
  const armIdle = useEffectEvent(() => {
    if (idleTimer.current) clearTimeout(idleTimer.current);
    idleTimer.current = setTimeout(() => setIdle(true), idleMs);
  });

  const markActive = useEffectEvent(() => {
    const now = Date.now();
    if (now - lastMark.current < 1000) return; // throttle 1/s
    lastMark.current = now;
    setIdle(false);
    armIdle();
  });

  const resume = useEffectEvent(() => {
    setIdle(false);
    lastMark.current = Date.now();
    armIdle();
  });

  // Subscribe once; markActive/armIdle stay fresh via useEffectEvent.
  useEffect(() => {
    const onVis = () => setVisible(document.visibilityState === "visible");
    onVis();

    document.addEventListener("visibilitychange", onVis);
    window.addEventListener("pointermove", markActive, { passive: true });
    window.addEventListener("keydown", markActive);
    window.addEventListener("pointerdown", markActive);

    return () => {
      document.removeEventListener("visibilitychange", onVis);
      window.removeEventListener("pointermove", markActive);
      window.removeEventListener("keydown", markActive);
      window.removeEventListener("pointerdown", markActive);
      if (idleTimer.current) clearTimeout(idleTimer.current);
    };
  }, []);

  // Re-arm when the idle window length changes (and on first mount).
  useEffect(() => {
    armIdle();
  }, [idleMs]);

  return { visible, idle, resume };
}
