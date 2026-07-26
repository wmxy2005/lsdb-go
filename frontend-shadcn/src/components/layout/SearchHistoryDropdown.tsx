import { History, X } from "lucide-react"
import { useTranslation } from "react-i18next"

interface SearchHistoryDropdownProps {
  entries: string[]
  onSelect: (keyword: string) => void
  onRemove: (keyword: string) => void
  onClearAll: () => void
}

export function SearchHistoryDropdown({ entries, onSelect, onRemove, onClearAll }: SearchHistoryDropdownProps) {
  const { t } = useTranslation()

  return (
    <div className="absolute left-0 right-0 top-full z-50 mt-2 overflow-hidden rounded-lg border border-border/40 bg-popover shadow-md">
      <div className="flex items-center justify-between px-3 pb-1 pt-2">
        <span className="text-[10px] font-semibold uppercase tracking-wider text-zinc-400 dark:text-zinc-500">
          {t("search.history")}
        </span>
        <button
          type="button"
          tabIndex={-1}
          onMouseDown={(e) => e.preventDefault()}
          onClick={onClearAll}
          className="text-[10px] text-zinc-400 transition-colors hover:text-zinc-700 dark:hover:text-zinc-200"
        >
          {t("search.clearHistory")}
        </button>
      </div>
      <div className="max-h-80 overflow-y-auto p-1">
        {entries.map((entry) => (
          <div key={entry} className="group relative">
            <button
              type="button"
              tabIndex={-1}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onSelect(entry)}
              className="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 pr-8 text-left text-xs text-zinc-600 transition-colors hover:bg-zinc-50 dark:text-zinc-400 dark:hover:bg-zinc-800/40"
            >
              <History className="size-3.5 shrink-0 text-zinc-400" />
              <span className="truncate">{entry}</span>
            </button>
            <button
              type="button"
              tabIndex={-1}
              aria-label={t("search.removeHistoryItem")}
              onMouseDown={(e) => e.preventDefault()}
              onClick={(e) => {
                e.stopPropagation()
                onRemove(entry)
              }}
              className="absolute right-2 top-1/2 flex size-5 -translate-y-1/2 items-center justify-center rounded-full text-zinc-400 opacity-0 transition-opacity hover:bg-zinc-200/70 hover:text-zinc-700 group-hover:opacity-100 dark:hover:bg-zinc-700/70 dark:hover:text-zinc-100"
            >
              <X className="size-3" />
            </button>
          </div>
        ))}
      </div>
    </div>
  )
}
