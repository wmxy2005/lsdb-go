import { Button } from "@/components/ui/button";
import { ClearableInput } from "@/components/ui/clearable-input";
import { FolderOpen, Plus, X } from "lucide-react";
import { useTranslation } from "react-i18next";

export interface MatchFolderRow {
  id: string;
  value: string;
}

let matchRowID = 0;

export function matchFolderRows(folders: string[]): MatchFolderRow[] {
  return folders.map((value) => ({ id: String(++matchRowID), value }));
}

// Match the server's normalization for change detection. Validation stays on
// the server so unsafe input produces a useful error instead of being omitted.
export function normalizeMatchFolders(folders: string[]): string[] {
  const values = folders.map((value) => {
    const trimmed = value.trim().replaceAll("\\", "/");
    if (trimmed.startsWith("/") || trimmed.includes(":")) return trimmed;
    return trimmed.split("/").filter((segment) => segment !== "" && segment !== ".").join("/") || trimmed;
  }).filter(Boolean);
  return [...new Set(values)].sort();
}

export function EditMatchFolders({ rows, onChange, disabled }: {
  rows: MatchFolderRow[];
  onChange: (rows: MatchFolderRow[]) => void;
  disabled: boolean;
}) {
  const { t } = useTranslation();
  return (
    <div className="space-y-3">
      <p className="text-[11px] leading-relaxed text-muted-foreground">{t("edit.matchFolders.hint")}</p>
      {rows.length > 0 ? (
        <div className="space-y-2">
          {rows.map((row, index) => (
            <div key={row.id} className="flex min-w-0 items-center gap-2">
              <FolderOpen aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
              <ClearableInput value={row.value} disabled={disabled}
                onChange={(event) => onChange(rows.map((current) => current.id === row.id ? { ...current, value: event.target.value } : current))}
                aria-label={t("edit.matchFolders.folder", { index: index + 1 })}
                placeholder={t("edit.matchFolders.placeholder")}
                className="h-9 min-w-0 flex-1 rounded-lg border-border/60 bg-background/50 text-xs"
                clearLabel={t("common.clear")} />
              <Button type="button" variant="ghost" size="icon" disabled={disabled}
                className="size-8 shrink-0 text-muted-foreground hover:text-destructive"
                aria-label={t("edit.matchFolders.remove", { index: index + 1 })}
                title={t("edit.matchFolders.remove", { index: index + 1 })}
                onClick={() => onChange(rows.filter((current) => current.id !== row.id))}>
                <X className="size-4" />
              </Button>
            </div>
          ))}
        </div>
      ) : <p className="text-xs text-muted-foreground">{t("edit.matchFolders.empty")}</p>}
      <Button type="button" variant="outline" size="sm" disabled={disabled}
        onClick={() => onChange([...rows, ...matchFolderRows([""])])}>
        <Plus className="size-3.5" />{t("edit.matchFolders.add")}
      </Button>
    </div>
  );
}
