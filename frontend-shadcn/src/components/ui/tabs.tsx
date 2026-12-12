import * as TabsPrimitive from '@radix-ui/react-tabs';
import { LayoutGroup, motion } from 'framer-motion';
import * as React from 'react';
import { cn } from '@/lib/utils';

const TabsValueContext = React.createContext<string | undefined>(undefined);
const TabsIndicatorContext = React.createContext<string>('tab');

function Tabs({
  value,
  defaultValue,
  onValueChange,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Root>) {
  const isControlled = value !== undefined;
  const [internal, setInternal] = React.useState(defaultValue);
  const current = isControlled ? value : internal;

  return (
    <TabsValueContext.Provider value={current}>
      <TabsPrimitive.Root
        value={value}
        defaultValue={defaultValue}
        onValueChange={(next) => {
          if (!isControlled) setInternal(next);
          onValueChange?.(next);
        }}
        {...props}
      />
    </TabsValueContext.Provider>
  );
}

const TabsList = React.forwardRef<
  React.ComponentRef<typeof TabsPrimitive.List>,
  React.ComponentPropsWithoutRef<typeof TabsPrimitive.List>
>(({ className, ...props }, ref) => {
  const id = React.useId();
  return (
    <LayoutGroup id={id}>
      <TabsIndicatorContext.Provider value={id}>
        <TabsPrimitive.List
          ref={ref}
          className={cn(
            'bg-muted text-muted-foreground inline-flex h-9 items-center justify-center rounded-lg p-1',
            className,
          )}
          {...props}
        />
      </TabsIndicatorContext.Provider>
    </LayoutGroup>
  );
});
TabsList.displayName = TabsPrimitive.List.displayName;

const TabsTrigger = React.forwardRef<
  React.ComponentRef<typeof TabsPrimitive.Trigger>,
  React.ComponentPropsWithoutRef<typeof TabsPrimitive.Trigger>
>(({ className, children, value, ...props }, ref) => {
  const currentValue = React.useContext(TabsValueContext);
  const selected = currentValue === value;
  const indicatorId = React.useContext(TabsIndicatorContext);
  return (
    <TabsPrimitive.Trigger
      ref={ref}
      value={value}
      className={cn(
        'relative z-0 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md px-3 py-1 text-sm font-medium transition-colors',
        'focus-visible:ring-ring/50 focus-visible:outline-none focus-visible:ring-2',
        'disabled:pointer-events-none disabled:opacity-50',
        'data-[state=active]:text-foreground',
        className,
      )}
      {...props}
    >
      {selected && (
        <motion.span
          layoutId={`${indicatorId}-indicator`}
          layoutDependency={currentValue}
          className="absolute inset-0 -z-10 rounded-md bg-background shadow-sm ring-1 ring-primary/20"
          transition={{ type: 'spring', stiffness: 420, damping: 32 }}
        />
      )}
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
