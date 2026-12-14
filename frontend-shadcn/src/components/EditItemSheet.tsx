import { deleteResource, uploadResource } from "@/api/resource";
import { deleteItem, newItem, queryItem, updateItem } from "@/api/items";
import { openFolder } from "@/api/cmd";
import type { ApiResult, ImageInfo, ItemInfo } from "@/api/types";
import { EditImageList } from "@/components/edit/EditImageList";
import {
  isMediaPreviewActive,
  isMediaPreviewTarget,
  MediaPreviewProvider,
  type VideoPreviewState,
} from "@/components/edit/MediaPreview";
import { EditMediaSection } from "@/components/edit/EditMediaSection";
import { EditResourceList } from "@/components/edit/EditResourceList";
import type { FileOption } from "@/components/edit/EditResourceList";
import { EditSection } from "@/components/edit/EditSection";
import { EditMatchFolders, matchFolderRows, normalizeMatchFolders, type MatchFolderRow } from "@/components/edit/EditMatchFolders";
import { ReferenceItemPicker } from "@/components/edit/ReferenceItemPicker";
import { EditTagInput } from "@/components/EditTagInput";
import { Button } from "@/components/ui/button";
import { DatePicker } from "@/components/ui/date-picker";
import { ClearableInput } from "@/components/ui/clearable-input";
import { Label } from "@/components/ui/label";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { invalidateItemReferenceData } from "@/lib/item-reference-cache";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { guardHistoryBack } from "@/lib/history-guard";
import { cn } from "@/lib/utils";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Loader2, Save, FolderOpen, FileText, RotateCcw, Pencil, Trash2, Maximize2, Minimize2, X } from "lucide-react";
import { apiErrorMessage } from "@/lib/api-error";

function EditSheetSkeleton() {
  return (
    <div className="space-y-6">
      {[1, 2, 3].map((i) => (
        <div
          key={i}
          className="space-y-4 rounded-xl border border-border/40 p-5 bg-card/30"
        >
          <Skeleton className="h-5 w-24 rounded-md" />
          <div className="space-y-3">
            <Skeleton className="h-9 w-full rounded-lg" />
            <Skeleton className="h-9 w-full rounded-lg" />
          </div>
        </div>
      ))}
    </div>
  );
}

const IMAGE_FILE_PATTERN = /\.(jpg|jpeg|png|gif|webp|bmp|svg)$/i;

function isGalleryImageFile(f: FileOption): boolean {
  if (f.type === "image" || f.type === "thumbnail") return true;
  if (f.type === "file" || !f.type) return IMAGE_FILE_PATTERN.test(f.name);
  return false;
}

function isPhotoSwipeTarget(target: EventTarget | null) {
  return target instanceof Element && Boolean(target.closest(".pswp"));
}

function isPhotoSwipeActive() {
  return document.querySelector(".pswp") !== null;
}

function PathBreadcrumb({
  parts,
  onOpen,
  title,
}: {
  parts: string[];
  onOpen?: () => void;
  title?: string;
}) {
  const filtered = parts.filter(Boolean);
  if (filtered.length === 0) return null;
  const baseClass =
    "flex items-center gap-1.5 text-[10px] font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider mt-1.5 font-mono truncate max-w-full";
  const content = (
    <>
      <FolderOpen className="size-3 shrink-0" />
      <span className="truncate">{filtered.join(" / ")}</span>
    </>
  );
  if (!onOpen) {
    return <div className={baseClass}>{content}</div>;
  }
  return (
    <button
      type="button"
      onClick={onOpen}
      title={title}
      aria-label={title}
      className={cn(
        baseClass,
        "cursor-pointer transition-colors hover:text-primary focus-visible:text-primary focus-visible:outline-none",
      )}
    >
      {content}
    </button>
  );
}

export function EditItemSheet({
  itemId,
  open,
  onOpenChange,
  onSaved,
  onDeleted,
}: {
  itemId: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSaved?: () => void;
  onDeleted?: () => void;
}) {
  const { t, i18n } = useTranslation();
  // `itemId` is the prop; `activeItemId` is the id actually being edited. After
  // creating a new item we adopt its returned id so the sheet flips into edit
  // mode and stays open for continued editing (and resource uploads).
  const [activeItemId, setActiveItemId] = useState(itemId);
  useEffect(() => {
    if (open) setActiveItemId(itemId);
  }, [open, itemId]);
  const isNew = activeItemId <= 0;
  const { data, isLoading } = useQuery({
    queryKey: ["item-edit", activeItemId],
    queryFn: ({ signal }) => queryItem(activeItemId, { noTrack: "1" }, signal),
    enabled: open && activeItemId > 0,
  });
  const item: ItemInfo | undefined = data?.success ? data.data : undefined;

  const [title, setTitle] = useState("");
  const [date, setDate] = useState("");
  const [content, setContent] = useState("");
  const [referenceId, setReferenceId] = useState<number | null>(null);
  const [matchRows, setMatchRows] = useState<MatchFolderRow[]>([]);
  const [base, setBase] = useState("");
  const [category, setCategory] = useState("");
  const [subcategory, setSubcategory] = useState("");
  const [name, setName] = useState("");
  const [nameEditEnabled, setNameEditEnabled] = useState(false);
  const [thumbnail, setThumbnail] = useState("");
  const [roll, setRoll] = useState("");
  const [trailer, setTrailer] = useState("");
  const [tags, setTags] = useState<string[]>([]);
  const [tags2, setTags2] = useState<string[]>([]);
  const [tags3, setTags3] = useState<string[]>([]);
  const [imgList, setImgList] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false);
  const [isMaximized, setIsMaximized] = useState(false);
  const [videoPreview, setVideoPreview] = useState<VideoPreviewState>(null);
  const nameInputRef = useRef<HTMLInputElement>(null);
  const queryClient = useQueryClient();

  useEffect(() => {
    if (open && isNew) {
      setReferenceId(null);
      setMatchRows([]);
    }
  }, [open, isNew, itemId]);

  useEffect(() => {
    if (!open) {
      setVideoPreview(null);
      setNameEditEnabled(false);
      setIsMaximized(false);
      setConfirmDeleteOpen(false);
    }
  }, [open]);

  // Browser Back closes the sheet instead of navigating away. Nested overlays
  // (image/video preview) register their own guard on top of this one, so Back
  // closes them first and only closes the sheet once they're gone.
  //
  // onOpenChange is read via a ref so a new callback identity on each parent
  // render can't re-run this effect — re-running it while a preview is open would
  // re-push the sheet's guard above the preview's, making Back close the sheet.
  //
  // Guard activation is also deferred one render past `open` becoming true (via
  // `guardActive`) so guardHistoryBack's history push/pop never runs during React
  // StrictMode's mount-time effect double-invoke. Callers that mount this
  // already-open (the items page) would otherwise churn the history stack on
  // mount and leave Back unable to close the panel; deferring to a post-mount
  // transition matches always-mounted callers and keeps a single clean push.
  const onOpenChangeRef = useRef(onOpenChange);
  onOpenChangeRef.current = onOpenChange;
  const [guardActive, setGuardActive] = useState(false);
  useEffect(() => {
    setGuardActive(open);
  }, [open]);
  useEffect(() => {
    if (!guardActive) return;
    return guardHistoryBack(() => onOpenChangeRef.current(false));
  }, [guardActive]);

  // Populate the form from the loaded item (or clear it when creating a new
  // one). Exposed as a callback so the Reset button can re-read the current
  // data and discard unsaved edits.
  const resetForm = useCallback(() => {
    setTitle(item?.title ?? "");
    setDate(String(item?.date ?? "").slice(0, 10));
    setContent(item?.content ?? "");
    setReferenceId(item?.reference_id ?? null);
    setMatchRows(matchFolderRows(item?.matchFolders ?? []));
    setBase(item?.base ?? "");
    setCategory(item?.category ?? "");
    setSubcategory(item?.subcategory ?? "");
    setName(item?.name ?? "");
    setNameEditEnabled(false);
    setThumbnail(item?.thumbnail ?? "");
    setRoll(item?.roll ?? "");
    setTrailer(item?.trailer ?? "");
    const t1: string[] = [],
      t2: string[] = [],
      t3: string[] = [];
    item?.tagList?.forEach((entry) => {
      const v = entry.value ?? entry.name ?? "";
      if (entry.type === "tag") t1.push(v);
      else if (entry.type === "tag2") t2.push(v);
      else if (entry.type === "tag3") t3.push(v);
    });
    setTags(t1);
    setTags2(t2);
    setTags3(t3);
    const imgNames = (item?.imgList ?? [])
      .map((img) => img.value ?? img.name ?? "")
      .filter(Boolean);
    setImgList(imgNames);
  }, [item]);

  useEffect(() => {
    if (item) resetForm();
  }, [item, resetForm]);

  const fileOptions: FileOption[] = (item?.fileList ?? [])
    .map((f) => ({
      name: typeof f === "string" ? f : (f.value ?? ""),
      type: typeof f === "string" ? "file" : f.type,
    }))
    .filter((f) => f.name);

  const fileList = fileOptions.map((f) => f.name);
  const imageFileList = fileOptions
    .filter(isGalleryImageFile)
    .map((f) => f.name);
  const imageSizes = useMemo(() => {
    const sizes: Record<string, { width?: number; height?: number }> = {};
    item?.imgList?.forEach((img) => {
      const filename = img.value ?? img.name ?? "";
      if (!filename) return;
      sizes[filename] = {
        width: img.width ?? img.w,
        height: img.height ?? img.h,
      };
    });
    return sizes;
  }, [item?.imgList]);

  const resBase = item?.base ?? base;
  const resCategory = item?.category ?? category;
  const resSubcategory = item?.subcategory ?? subcategory;
  const resName = item?.name ?? name;
  const trimmedName = name.trim();
  const canEditName = isNew || nameEditEnabled;
  const showNameEditButton = !isNew && !nameEditEnabled;
  const shouldSubmitName = isNew || nameEditEnabled;
  const isRenameDirty =
    !isNew && nameEditEnabled && trimmedName !== (item?.name ?? "");

  const buildPayload = () => {
    const payload: Record<string, unknown> = {
      title,
      date,
      content,
      base,
      category,
      subcategory,
      thumbnail: thumbnail || "",
      roll: roll || "",
      trailer: trailer || "",
      tags,
      tags2,
      tags3,
      images: imgList,
    };
    if (shouldSubmitName) payload.name = trimmedName;
    if (isNew || referenceId !== (item?.reference_id ?? null)) payload.reference_id = referenceId;
    const matchFolders = normalizeMatchFolders(matchRows.map((row) => row.value));
    if (isNew || JSON.stringify(matchFolders) !== JSON.stringify(normalizeMatchFolders(item?.matchFolders ?? []))) {
      payload.matchFolders = matchFolders;
    }
    return payload;
  };

  const handleSave = async () => {
    if (!isNew && !item) return;
    if (!isNew && nameEditEnabled && trimmedName === "") {
      toast.error(t("edit.rename.nameRequired"));
      return;
    }
    setSaving(true);
    const payload = buildPayload();
    try {
      const res = isNew ? await newItem(payload) : await updateItem(activeItemId, payload);
      if (res.success) {
        toast.success(t("toast.saveSuccess"));
        const created = res.data;
        const newId = created?.id ?? 0;
        if (created && newId > 0) {
          queryClient.setQueryData(["item-edit", newId], res);
          queryClient.setQueryData(["item", newId], res);
        }
        if (isNew && newId > 0) {
          // Keep the sheet open for continued editing and resource uploads.
          setActiveItemId(newId);
        } else {
          onOpenChange(false);
        }
        invalidateItemReferenceData(queryClient);
        onSaved?.();
      } else {
        toast.error(apiErrorMessage(t, res.message, "toast.saveFailed"));
      }
    } catch (error) {
      toast.error(apiErrorMessage(t, error instanceof Error ? error.message : undefined, "toast.saveFailed"));
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    setDeleting(true);
    const res = await deleteItem(activeItemId);
    setDeleting(false);
    if (res.success) {
      toast.success(t("toast.deleted"));
      invalidateItemReferenceData(queryClient);
      setConfirmDeleteOpen(false);
      onOpenChange(false);
      // Detail-page callers navigate away (the item is gone); list callers refetch.
      (onDeleted ?? onSaved)?.();
    } else {
      toast.error(apiErrorMessage(t, res.message, "toast.deleteFailed"));
    }
  };

  const handleReset = () => {
    resetForm();
    toast.success(t("toast.resetDone"));
  };

  const handleOpenFolder = async () => {
    if (!item) return;
    const path = [item.base, item.category, item.subcategory, item.name]
      .filter(Boolean)
      .join("/");
    if (!path) return;
    const res = await openFolder(path);
    if (res.success) toast.success(t("toast.openFolderSuccess"));
    else toast.error(res.message ?? t("toast.openFolderFailed"));
  };

  const handleEnableNameEdit = () => {
    setNameEditEnabled(true);
    requestAnimationFrame(() => nameInputRef.current?.focus());
  };

  const resourcePath = (filename: string) => ({
    base: resBase,
    category: resCategory,
    subcategory: resSubcategory,
    name: resName,
    filename,
  });

  const refreshEditData = () => {
    queryClient.invalidateQueries({ queryKey: ["item-edit", activeItemId] });
    onSaved?.();
  };

  const uploadFile = async (file: File) => {
    const res = await uploadResource(resourcePath(file.name), file);
    if (res.success) {
      toast.success(t("toast.uploadSuccess"));
      refreshEditData();
    } else {
      toast.error(res.message ?? t("toast.uploadFailed"));
    }
  };

  const handleDeleteFile = async (filename: string) => {
    const res = await deleteResource(resourcePath(filename));
    if (res.success) {
      toast.success(t("toast.deleted"));
      // Drop the file from the cached item so it leaves the resource list (and any
      // gallery/thumbnail reference) immediately; saving later persists the change.
      queryClient.setQueryData<ApiResult<ItemInfo>>(["item-edit", activeItemId], (old) => {
        if (!old?.success || !old.data) return old;
        const data = old.data;
        const keepImage = (img: ImageInfo) => (img.value ?? img.name) !== filename;
        return {
          ...old,
          data: {
            ...data,
            thumbnail: data.thumbnail === filename ? "" : data.thumbnail,
            roll: data.roll === filename ? "" : data.roll,
            trailer: data.trailer === filename ? "" : data.trailer,
            imgList: data.imgList?.filter(keepImage),
            imgList1: data.imgList1?.filter(keepImage),
            imgList2: data.imgList2?.filter(keepImage),
            fileList: data.fileList?.filter((file) => file.value !== filename),
          },
        };
      });
    } else {
      toast.error(res.message ?? t("toast.deleteFailed"));
    }
  };

  const showLoading = !isNew && isLoading;

  const handleOpenChange = (next: boolean) => {
    if (
      !next &&
      (isPhotoSwipeActive() || isMediaPreviewActive() || videoPreview !== null || confirmDeleteOpen)
    )
      return;
    if (!next) setVideoPreview(null);
    onOpenChange(next);
  };

  const isOutsidePreviewTarget = (target: EventTarget | null) =>
    isPhotoSwipeTarget(target) || isMediaPreviewTarget(target);
  const maximizeLabel = t(
    isMaximized ? "common.restore" : "common.maximize",
    isMaximized ? "Restore" : "Maximize",
  );
  const closeLabel = t("common.close", "Close");

  return (
    <>
    <Sheet open={open} onOpenChange={handleOpenChange} modal={false}>
      {open &&
        createPortal(
          <div
            className="fixed inset-0 z-40 bg-black/50 animate-fade-in"
            aria-hidden="true"
          />,
          document.body,
        )}
      <SheetContent
        showCloseButton={false}
        className={cn(
          "flex h-full w-full flex-col gap-0 p-0 sm:max-w-2xl border-l border-border/40 bg-background/95 backdrop-blur-md",
          isMaximized &&
            "!inset-0 !h-[100svh] !w-screen !max-w-none !border-0 sm:!max-w-none",
        )}
        onOpenAutoFocus={(e) => e.preventDefault()}
        onPointerDownOutside={(e) => {
          if (isOutsidePreviewTarget(e.target)) e.preventDefault();
        }}
        onInteractOutside={(e) => {
          if (isOutsidePreviewTarget(e.target)) e.preventDefault();
        }}
        onFocusOutside={(e) => {
          if (isOutsidePreviewTarget(e.target)) e.preventDefault();
        }}
        onEscapeKeyDown={(e) => {
          if (isPhotoSwipeActive() || isMediaPreviewActive() || confirmDeleteOpen)
            e.preventDefault();
        }}
      >
        <div className="absolute right-4 top-4 z-20 flex items-center gap-0.5 rounded-md border border-border/50 bg-background/80 p-0.5 shadow-sm shadow-black/5 backdrop-blur-md dark:bg-zinc-950/70">
          <button
            type="button"
            aria-label={maximizeLabel}
            title={maximizeLabel}
            onClick={() => setIsMaximized((prev) => !prev)}
            className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
          >
            {isMaximized ? (
              <Minimize2 className="size-3.5" />
            ) : (
              <Maximize2 className="size-3.5" />
            )}
          </button>
          <button
            type="button"
            aria-label={closeLabel}
            title={closeLabel}
            onClick={() => handleOpenChange(false)}
            className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
          >
            <X className="size-3.5" />
          </button>
        </div>
        <MediaPreviewProvider
          videoPreview={videoPreview}
          onVideoPreviewChange={setVideoPreview}
        >
          <SheetHeader className="shrink-0 space-y-1 border-b border-border/40 px-6 py-5 pr-24 text-left relative bg-zinc-50/50 dark:bg-zinc-900/10">
            <SheetTitle className="flex items-center gap-2 text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-50">
              <span>{isNew ? t("edit.sheet.titleNew") : t("edit.sheet.titleEdit")}</span>
              {!isNew && (
                <span className="font-mono text-sm font-normal text-muted-foreground">
                  #{activeItemId}
                </span>
              )}
            </SheetTitle>
            <SheetDescription className="text-xs text-muted-foreground">
              {t("edit.sheet.description")}
            </SheetDescription>
            {!isNew && item && (
              <PathBreadcrumb
                parts={[
                  item.base ?? "",
                  item.category ?? "",
                  item.subcategory ?? "",
                  item.name ?? "",
                ]}
                onOpen={handleOpenFolder}
                title={t("action.openFolder")}
              />
            )}
          </SheetHeader>

          <div className="flex-1 overflow-y-auto px-6 py-6 space-y-6">
            {showLoading ? (
              <EditSheetSkeleton />
            ) : (
              <div className="space-y-6">
                <EditSection title={t("edit.section.storagePath")}>
                  <div
                    className={cn(
                      "grid grid-cols-1 gap-4 sm:grid-cols-2",
                      isMaximized && "lg:grid-cols-4",
                    )}
                  >
                    <div className="space-y-1.5">
                      <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                        {t("edit.field.base")}
                      </Label>
                      <ClearableInput
                        value={base}
                        onChange={(e) => setBase(e.target.value)}
                        placeholder={t("edit.field.basePlaceholder")}
                        className="h-9 bg-background/50 border-border/60 rounded-lg text-xs"
                        clearLabel={t("common.clear")}
                        disabled={!isNew}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                        {t("edit.field.category")}
                      </Label>
                      <ClearableInput
                        value={category}
                        onChange={(e) => setCategory(e.target.value)}
                        placeholder={t("edit.field.categoryPlaceholder")}
                        className="h-9 bg-background/50 border-border/60 rounded-lg text-xs"
                        clearLabel={t("common.clear")}
                        disabled={!isNew}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                        {t("edit.field.subcategory")}
                      </Label>
                      <ClearableInput
                        value={subcategory}
                        onChange={(e) => setSubcategory(e.target.value)}
                        placeholder={t("edit.field.subcategoryPlaceholder")}
                        className="h-9 bg-background/50 border-border/60 rounded-lg text-xs"
                        clearLabel={t("common.clear")}
                        disabled={!isNew}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                        {t("edit.field.name")}
                      </Label>
                      <div className="relative">
                        <ClearableInput
                          ref={nameInputRef}
                          value={name}
                          onChange={(e) => setName(e.target.value)}
                          placeholder={t("edit.field.namePlaceholder")}
                          className={`h-9 bg-background/50 border-border/60 rounded-lg text-xs ${showNameEditButton ? "pr-9" : ""}`}
                          clearLabel={t("common.clear")}
                          disabled={!canEditName}
                        />
                        {showNameEditButton && (
                          <button
                            type="button"
                            aria-label={t("edit.rename.enable")}
                            title={t("edit.rename.enable")}
                            onClick={handleEnableNameEdit}
                            className="absolute right-2 top-1/2 flex size-5 -translate-y-1/2 items-center justify-center rounded-full text-muted-foreground/70 transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                          >
                            <Pencil className="size-3.5" />
                          </button>
                        )}
                      </div>
                    </div>
                  </div>
                  {!isNew && (
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      {isRenameDirty
                        ? t("edit.rename.pendingHint")
                        : t("edit.rename.hint")}
                    </p>
                  )}
                </EditSection>

                <EditSection title={t("edit.section.associations")}>
                  <div className="space-y-1.5">
                    <Label htmlFor="edit-reference-id" className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                      {t("edit.reference.label")}
                    </Label>
                    <ReferenceItemPicker
                      id="edit-reference-id"
                      value={referenceId}
                      currentItemId={activeItemId}
                      onValueChange={setReferenceId}
                      active={open}
                      disabled={saving || deleting}
                    />
                    <p className="text-[11px] leading-relaxed text-muted-foreground">{t("edit.reference.hint")}</p>
                  </div>
                  <div className="space-y-3 border-t border-border/40 pt-4">
                    <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                      {t("edit.matchFolders.title")}
                    </Label>
                    <EditMatchFolders rows={matchRows} onChange={setMatchRows} disabled={saving || deleting} />
                  </div>
                </EditSection>

                <EditSection title={t("edit.section.basicInfo")}>
                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                        {t("edit.field.title")}
                      </Label>
                      <div className="relative">
                        <FileText className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-zinc-400" />
                        <ClearableInput
                          value={title}
                          onChange={(e) => setTitle(e.target.value)}
                          placeholder={t("edit.field.titlePlaceholder")}
                          className="pl-9 h-9 bg-background/50 border-border/60 rounded-lg text-xs"
                          clearLabel={t("common.clear")}
                        />
                      </div>
                    </div>
                    <div className="space-y-1.5">
                      <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                        {t("edit.field.publishDate")}
                      </Label>
                      <DatePicker
                        value={date}
                        onChange={setDate}
                        locale={i18n.language}
                        placeholder={t("items.filter.datePlaceholder")}
                        todayLabel={t("items.filter.dateToday")}
                        clearLabel={t("items.filter.dateClear")}
                      />
                    </div>
                  </div>
                  <div className="space-y-1.5">
                    <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">
                      {t("edit.field.content")}
                    </Label>
                    <Textarea
                      value={content}
                      onChange={(e) => setContent(e.target.value)}
                      placeholder={t("edit.field.contentPlaceholder")}
                      rows={5}
                      className="bg-background/50 border-border/60 rounded-lg text-xs resize-none leading-relaxed"
                    />
                  </div>
                </EditSection>

                <EditSection title={t("edit.section.tags")}>
                  <div className="space-y-4">
                    <EditTagInput
                      label={t("edit.tag.primary")}
                      tags={tags}
                      onChange={setTags}
                    />
                    <EditTagInput
                      label={t("edit.tag.secondary")}
                      tags={tags2}
                      onChange={setTags2}
                    />
                    <EditTagInput
                      label={t("edit.tag.tertiary")}
                      tags={tags3}
                      onChange={setTags3}
                    />
                  </div>
                </EditSection>

                <EditSection title={t("edit.section.media")}>
                  <EditMediaSection
                    fileList={fileList}
                    thumbnail={thumbnail}
                    roll={roll}
                    trailer={trailer}
                    onThumbnailChange={setThumbnail}
                    onRollChange={setRoll}
                    onTrailerChange={setTrailer}
                    base={resBase}
                    category={resCategory}
                    subcategory={resSubcategory}
                    name={resName}
                  />
                </EditSection>

                <EditSection title={t("edit.section.gallery")}>
                  <EditImageList
                    imgList={imgList}
                    onChange={setImgList}
                    imageSizes={imageSizes}
                    availableFiles={imageFileList}
                    base={resBase}
                    category={resCategory}
                    subcategory={resSubcategory}
                    name={resName}
                    isMaximized={isMaximized}
                  />
                </EditSection>

                {!isNew && (
                  <EditSection title={t("edit.section.resources")}>
                    <EditResourceList
                      files={fileOptions}
                      onDelete={handleDeleteFile}
                      onUpload={uploadFile}
                      base={resBase}
                      category={resCategory}
                      subcategory={resSubcategory}
                      name={resName}
                      isMaximized={isMaximized}
                    />
                  </EditSection>
                )}
              </div>
            )}
          </div>

          <div className="flex shrink-0 items-center justify-between gap-2.5 border-t border-border/40 px-6 py-4 bg-zinc-50/50 dark:bg-zinc-900/10">
            {!isNew ? (
              <div className="flex items-center gap-1.5">
                <Button
                  variant="ghost"
                  onClick={handleReset}
                  disabled={saving || showLoading || deleting}
                  title={t("edit.reset")}
                  aria-label={t("edit.reset")}
                  className="h-9 text-xs font-semibold text-muted-foreground hover:text-foreground hover:bg-zinc-100 dark:hover:bg-zinc-800/60 transition-colors flex items-center gap-2"
                >
                  <RotateCcw className="size-3.5" />
                  <span className="hidden sm:inline">{t("edit.reset")}</span>
                </Button>
                <Button
                  variant="ghost"
                  onClick={() => setConfirmDeleteOpen(true)}
                  disabled={saving || showLoading || deleting}
                  title={t("edit.delete")}
                  aria-label={t("edit.delete")}
                  className="h-9 text-xs font-semibold text-destructive hover:text-destructive hover:bg-destructive/10 transition-colors flex items-center gap-2"
                >
                  <Trash2 className="size-3.5" />
                  <span className="hidden sm:inline">{t("edit.delete")}</span>
                </Button>
              </div>
            ) : (
              <span />
            )}
            <div className="flex items-center gap-2.5">
              <Button
                variant="outline"
                onClick={() => handleOpenChange(false)}
                disabled={saving}
                className="h-9 text-xs font-semibold"
              >
                {t("common.cancel")}
              </Button>
              <Button
                onClick={handleSave}
                disabled={saving || showLoading}
                className="h-9 text-xs font-semibold flex items-center gap-2"
              >
                {saving ? (
                  <>
                    <Loader2 className="size-3.5 animate-spin" />
                    {t("edit.saving")}
                  </>
                ) : (
                  <>
                    <Save className="size-3.5" />
                    {t("edit.save")}
                  </>
                )}
              </Button>
            </div>
          </div>
        </MediaPreviewProvider>
      </SheetContent>
    </Sheet>

      <Dialog open={confirmDeleteOpen} onOpenChange={setConfirmDeleteOpen}>
        <DialogContent className="max-w-sm rounded-xl border-border/40">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <Trash2 className="size-4" />
              {t("edit.deleteConfirm.title")}
            </DialogTitle>
            <DialogDescription className="pt-1 leading-relaxed">
              {t("edit.deleteConfirm.description")}
            </DialogDescription>
          </DialogHeader>
          <div className="flex justify-end gap-2.5 pt-2">
            <Button
              variant="outline"
              onClick={() => setConfirmDeleteOpen(false)}
              disabled={deleting}
              className="h-9 text-xs font-semibold"
            >
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={handleDelete}
              disabled={deleting}
              className="h-9 text-xs font-semibold flex items-center gap-2"
            >
              {deleting ? <Loader2 className="size-3.5 animate-spin" /> : <Trash2 className="size-3.5" />}
              {t("edit.deleteConfirm.confirm")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  );
}
