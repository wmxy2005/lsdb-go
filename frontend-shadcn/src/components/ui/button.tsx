import { Slot } from '@radix-ui/react-slot';
import { cva, type VariantProps } from 'class-variance-authority';
import * as React from 'react';
import { cn } from '@/lib/utils';

const fillExpand = 'btn-fill-expand relative';

const buttonVariants = cva(
  'inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-full text-sm font-medium cursor-pointer transition-[color,border-color] duration-[350ms] ease disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg:not([class*=size-])]:size-4 shrink-0 outline-none focus-visible:ring-ring/50 focus-visible:ring-[3px]',
  {
    variants: {
      variant: {
        default: cn(
          fillExpand,
          'bg-primary text-primary-foreground after:bg-btn-solid-overlay',
        ),
        destructive: cn(
          fillExpand,
          'bg-destructive text-white after:bg-btn-solid-overlay',
        ),
        outline: cn(
          fillExpand,
          'border border-border/70 bg-transparent text-foreground after:bg-btn-outline-overlay hover:border-primary-soft-border data-[state=open]:border-primary-soft-border',
        ),
        secondary: cn(
          fillExpand,
          'border border-border/70 bg-transparent text-foreground after:bg-btn-outline-overlay hover:border-primary-soft-border data-[state=open]:border-primary-soft-border',
        ),
        ghost: 'hover:bg-accent hover:text-accent-foreground',
        link: 'text-primary underline-offset-4 hover:underline',
      },
      size: {
        default: 'h-9 px-4 py-2',
        sm: 'h-8 px-3 text-xs',
        lg: 'h-10 px-6',
        icon: 'size-9',
      },
    },
    defaultVariants: { variant: 'default', size: 'default' },
  },
);

const Button = React.forwardRef<
  HTMLButtonElement,
  React.ComponentProps<'button'> &
    VariantProps<typeof buttonVariants> & { asChild?: boolean }
>(({ className, variant, size, asChild = false, ...props }, ref) => {
  const Comp = asChild ? Slot : 'button';
  return (
    <Comp
      className={cn(buttonVariants({ variant, size, className }))}
      ref={ref}
      {...props}
    />
  );
});
Button.displayName = 'Button';

export { Button, buttonVariants };
