import * as TabsPrimitive from '@radix-ui/react-tabs';
import * as React from 'react';
import { cn } from '@/lib/utils';

const Tabs = TabsPrimitive.Root;
const INDICATOR_TRANSITION = 'transform 300ms cubic-bezier(0.22, 1, 0.36, 1), width 300ms cubic-bezier(0.22, 1, 0.36, 1), height 300ms cubic-bezier(0.22, 1, 0.36, 1)';

const TabsList = React.forwardRef<
  React.ComponentRef<typeof TabsPrimitive.List>,
  React.ComponentPropsWithoutRef<typeof TabsPrimitive.List>
>(({ className, children, asChild, ...props }, ref) => {
  const [list, setList] = React.useState<HTMLDivElement | null>(null);
  const indicatorRef = React.useRef<HTMLSpanElement>(null);
  const listRef = React.useCallback((node: HTMLDivElement | null) => {
    setList(node);
    if (typeof ref === 'function') ref(node);
    else if (ref) ref.current = node;
  }, [ref]);

  React.useLayoutEffect(() => {
    const indicator = indicatorRef.current;
    if (!list || !indicator) return;
    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
    let selectedTab: HTMLElement | null = null;
    let box: { left: number; top: number; width: number; height: number } | null = null;

    const tabs = () => Array.from(list.querySelectorAll<HTMLElement>('[role="tab"]'))
      .filter((tab) => tab.closest('[role="tablist"]') === list);
    const update = () => {
      const selected = tabs().find((tab) => tab.dataset.state === 'active');
      if (!selected || !selected.offsetWidth || !selected.offsetHeight) {
        indicator.style.transition = 'none';
        indicator.style.opacity = '0';
        selectedTab = null;
        box = null;
        return;
      }
      // Offset geometry ignores the trigger's pressed/hover scale transforms.
      let left = 0;
      let top = 0;
      let parent: HTMLElement | null = selected;
      while (parent && parent !== list) {
        left += parent.offsetLeft;
        top += parent.offsetTop;
        const offsetParent = parent.offsetParent as HTMLElement | null;
        if (offsetParent && offsetParent !== list) {
          left += offsetParent.clientLeft;
          top += offsetParent.clientTop;
        }
        parent = offsetParent;
      }
      const next = { left, top, width: selected.offsetWidth, height: selected.offsetHeight };
      const changedTab = selectedTab !== selected;
      if (!changedTab && box?.left === next.left && box.top === next.top && box.width === next.width && box.height === next.height) return;
      indicator.style.transition = box && !reducedMotion.matches ? INDICATOR_TRANSITION : 'none';
      indicator.style.transform = `translate(${left}px, ${top}px)`;
      indicator.style.width = `${next.width}px`;
      indicator.style.height = `${next.height}px`;
      indicator.style.opacity = '1';
      selectedTab = selected;
      box = next;
    };
    const resizeObserver = new ResizeObserver(update);
    const observeTabs = () => {
      resizeObserver.disconnect();
      resizeObserver.observe(list);
      tabs().forEach((tab) => resizeObserver.observe(tab));
      update();
    };
    const mutationObserver = new MutationObserver((records) => {
      const changes = records.filter((record) => record.target !== indicator);
      if (changes.some((record) => record.type === 'childList')) observeTabs();
      else if (changes.length) update();
    });
    mutationObserver.observe(list, {
      subtree: true, childList: true, attributes: true,
      attributeFilter: ['data-state', 'disabled', 'class', 'style', 'data-orientation'],
    });
    const motionChange = () => {
      if (reducedMotion.matches) indicator.style.transition = 'none';
      update();
    };
    reducedMotion.addEventListener('change', motionChange);
    observeTabs();
    return () => {
      resizeObserver.disconnect();
      mutationObserver.disconnect();
      reducedMotion.removeEventListener('change', motionChange);
    };
  }, [list]);

  const indicator = <span ref={indicatorRef} aria-hidden="true" data-slot="tabs-indicator"
    className="pointer-events-none absolute left-0 top-0 z-0 rounded-md bg-background shadow-sm ring-1 ring-primary/20"
    style={{ opacity: 0 }} />;
  const content = asChild && React.isValidElement<{ children?: React.ReactNode }>(children)
    ? React.cloneElement(children, undefined, indicator, children.props.children)
    : <>{indicator}{children}</>;
  return (
    <TabsPrimitive.List
      ref={listRef}
      asChild={asChild}
      className={cn(
        'relative isolate bg-muted text-muted-foreground inline-flex h-9 items-center justify-center rounded-lg p-1',
        className,
      )}
      {...props}
    >{content}</TabsPrimitive.List>
  );
});
TabsList.displayName = TabsPrimitive.List.displayName;

const TabsTrigger = React.forwardRef<
  React.ComponentRef<typeof TabsPrimitive.Trigger>,
  React.ComponentPropsWithoutRef<typeof TabsPrimitive.Trigger>
>(({ className, children, value, ...props }, ref) => {
  return (
    <TabsPrimitive.Trigger
      ref={ref}
      value={value}
      className={cn(
        'relative z-10 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md px-3 py-1 text-sm font-medium transition-colors motion-reduce:transition-none',
        'focus-visible:ring-ring/50 focus-visible:outline-none focus-visible:ring-2',
        'disabled:pointer-events-none disabled:opacity-50',
        'data-[state=active]:text-foreground',
        className,
      )}
      {...props}
    >
      {children}
    </TabsPrimitive.Trigger>
  );
});
TabsTrigger.displayName = TabsPrimitive.Trigger.displayName;

const TabsContent = React.forwardRef<
  React.ComponentRef<typeof TabsPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof TabsPrimitive.Content>
>(({ className, ...props }, ref) => (
  <TabsPrimitive.Content
    ref={ref}
    className={cn('focus-visible:outline-none', className)}
    {...props}
  />
));
TabsContent.displayName = TabsPrimitive.Content.displayName;

export { Tabs, TabsContent, TabsList, TabsTrigger };
