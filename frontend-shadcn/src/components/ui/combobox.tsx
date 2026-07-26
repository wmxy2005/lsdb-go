import { Check, ChevronDown, X } from 'lucide-react';
import * as React from 'react';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { cn } from '@/lib/utils';

export type ComboboxOption = {
  value: string;
  label: string;
  disabled?: boolean;
  keywords?: string[];
};

export type ComboboxGroup = {
  label: string;
  options: ComboboxOption[];
};

export type ComboboxEntry = ComboboxOption | ComboboxGroup;

function isGroup(entry: ComboboxEntry): entry is ComboboxGroup {
  return 'options' in entry;
}

const DEFAULT_SEARCH_THRESHOLD = 8;

type ComboboxProps = {
  options: ComboboxEntry[];
  value: string;
  onValueChange: (value: string) => void;
  placeholder?: string;
  searchPlaceholder?: string;
  emptyText?: string;
  /** Search input appears once the flattened option count reaches this. Pass Infinity to disable search. */
  searchThreshold?: number;
  clearable?: boolean;
  clearLabel?: string;
  disabled?: boolean;
  modal?: boolean;
  id?: string;
  className?: string;
  contentClassName?: string;
  align?: 'start' | 'center' | 'end';
};

export function Combobox({
  options,
  value,
  onValueChange,
  placeholder,
  searchPlaceholder,
  emptyText,
  searchThreshold = DEFAULT_SEARCH_THRESHOLD,
  clearable = false,
  clearLabel,
  disabled = false,
  modal = true,
  id,
  className,
  contentClassName,
  align = 'start',
}: ComboboxProps) {
  const [open, setOpen] = React.useState(false);

  const flatOptions = React.useMemo(
    () => options.flatMap((entry) => (isGroup(entry) ? entry.options : [entry])),
    [options],
  );
  const selected = flatOptions.find((opt) => opt.value === value);
  const showSearch = flatOptions.length >= searchThreshold;
  const showClear = clearable && !!value && !disabled;
  // A stale value (e.g. a file removed from disk) still shows as raw text instead of a blank trigger.
  const display = selected?.label ?? value;

  const renderOption = (option: ComboboxOption, indented: boolean) => (
    <CommandItem
      key={option.value}
      value={option.value}
      keywords={[option.label, ...(option.keywords ?? [])]}
      disabled={option.disabled}
      onSelect={() => {
        // cmdk normalizes its callback argument; close over the exact value instead.
        onValueChange(option.value);
        setOpen(false);
      }}
      className={cn('text-xs rounded-md whitespace-normal break-all', indented && 'pl-5')}
    >
      <span className="min-w-0 flex-1">{option.label}</span>
      <span className="absolute right-2 flex size-3.5 items-center justify-center">
        {value === option.value && <Check className="size-4" />}
      </span>
    </CommandItem>
  );

  return (
    <Popover open={open} onOpenChange={setOpen} modal={modal}>
      <div className={cn('relative min-w-0', className)}>
        <PopoverTrigger asChild>
          <button
            type="button"
            role="combobox"
            aria-expanded={open}
            id={id}
            disabled={disabled}
            title={display || undefined}
            className={cn(
              'flex h-9 w-full min-w-0 items-center justify-between gap-2 rounded-lg border border-border/60 bg-background/50 px-3 py-2 text-xs font-medium shadow-none outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-primary/40 disabled:cursor-not-allowed disabled:opacity-50',
              showClear && 'pr-8',
            )}
          >
            {display ? (
              <span className="min-w-0 flex-1 truncate text-left">{display}</span>
            ) : (
              <span className="min-w-0 flex-1 truncate text-left text-muted-foreground">{placeholder}</span>
            )}
            <ChevronDown className="size-4 shrink-0 opacity-50" />
          </button>
        </PopoverTrigger>
        {showClear && (
          <button
            type="button"
            aria-label={clearLabel}
            className="absolute right-8 top-1/2 z-10 -translate-y-1/2 rounded p-0.5 text-muted-foreground transition-colors hover:text-foreground"
            onPointerDown={(e) => e.preventDefault()}
            onClick={(e) => {
              e.stopPropagation();
              onValueChange('');
            }}
          >
            <X className="size-3.5" />
          </button>
        )}
      </div>
      <PopoverContent
        align={align}
        className={cn(
          'p-0 rounded-lg border-border/40 min-w-[var(--radix-popover-trigger-width)] w-auto max-w-[min(24rem,calc(100vw-2rem))]',
          contentClassName,
        )}
      >
        <Command defaultValue={value || undefined} shouldFilter={showSearch}>
          {/* cmdk keyboard navigation relies on the focused input; keep it mounted even below the threshold. */}
          {showSearch ? (
            <CommandInput placeholder={searchPlaceholder} />
          ) : (
            <div className="sr-only">
              <CommandInput placeholder={searchPlaceholder} />
            </div>
          )}
          <CommandList className="p-1 max-h-[min(24rem,calc(var(--radix-popover-content-available-height)-3rem))]">
            <CommandEmpty>{emptyText}</CommandEmpty>
            {options.map((entry) =>
              isGroup(entry) ? (
                <CommandGroup key={`group-${entry.label}`} heading={entry.label}>
                  {entry.options.map((option) => renderOption(option, true))}
                </CommandGroup>
              ) : (
                renderOption(entry, false)
              ),
            )}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
