import { guardHistoryBack } from '@/lib/history-guard';
import { useEffect, useRef, useState } from 'react';

type OverlayOpenProps = {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
};

export function useOverlayOpen({ open: controlledOpen, defaultOpen = false, onOpenChange }: OverlayOpenProps) {
  const [internalOpen, setInternalOpen] = useState(defaultOpen);
  const open = controlledOpen ?? internalOpen;
  const changeOpen = (next: boolean) => {
    if (controlledOpen === undefined) setInternalOpen(next);
    onOpenChange?.(next);
  };
  const changeOpenRef = useRef(changeOpen);
  changeOpenRef.current = changeOpen;
  const [guardActive, setGuardActive] = useState(false);
  const [backAttempts, setBackAttempts] = useState(0);

  // Defer registration so initially open overlays do not push and pop history
  // during StrictMode's initial effect replay.
  useEffect(() => {
    setGuardActive(open);
  }, [open]);

  useEffect(() => {
    if (!guardActive || !open) return;
    return guardHistoryBack(() => {
      changeOpenRef.current(false);
      // A controlled overlay may reject closing while saving. Re-register its
      // guard if it stays open, so the next Back still cannot leave the page.
      setBackAttempts((attempts) => attempts + 1);
    });
  }, [guardActive, open, backAttempts]);

  return { open, onOpenChange: changeOpen };
}
