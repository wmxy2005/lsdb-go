import { openFolder } from "@/api/cmd";
import { queryItem } from "@/api/items";
import type { ItemInfo } from "@/api/types";
import { CONFIG } from "@/constants";
import { MasonryGallery } from "@/components/MasonryGallery";
import { LocalFolderMatchBadge } from "@/components/LocalFolderMatchBadge";
import { ReferenceItemSummary } from "@/components/ReferenceItemSummary";
import { PageActionButton, PageActions } from "@/components/common/PageActions";
import { ErrorState } from "@/components/common/ErrorState";
import { Badge } from "@/components/ui/badge";
import { CopyableBadge } from "@/components/CopyableBadge";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Card, CardContent } from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { usePageTitle } from "@/hooks/use-page-title-context";
import { useAuth } from "@/hooks/use-auth";
import { useItemFavorite } from "@/hooks/use-item-favorite";
import { getItemsScrollContainer } from "@/lib/items-page-cache";
import { copyToClipboard } from "@/lib/clipboard";
import { toReferenceItem } from "@/lib/item-reference";
import { PHOTOSWIPE_DETAIL_OPTIONS, attachPreviewHistory } from "@/lib/photoswipe";
import { resolveBaseColor, resolveTagColor, resolveTagUrl, resolveUrl } from "@/lib/resource-url";
import { cn } from "@/lib/utils";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  FolderOpen,
  Heart,
  Loader2,
  Pencil,
  AlignLeft,
  Link2,
  RefreshCw,
  Calendar,
  Clock,
  Tag,
  ChevronLeft,
  Image as ImageIcon,
} from "lucide-react";
import { lazy, Suspense, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router-dom";
import { Gallery, Item as PsItem } from "react-photoswipe-gallery";
import { toast } from "sonner";

const EditItemSheet = lazy(() =>
  import("@/components/EditItemSheet").then((m) => ({ default: m.EditItemSheet })),
);
const ConsoleDialog = lazy(() =>
  import("@/components/ConsoleDialog").then((m) => ({ default: m.ConsoleDialog })),
);
const ItemVideoPlayer = lazy(() =>
  import("@/components/ItemVideoPlayer").then((m) => ({ default: m.ItemVideoPlayer })),
);

function formatUpdatedAt(value?: string) {
  const raw = String(value ?? "").trim();
  if (!raw) return "";

  const normalized = raw.replace("T", " ");
  const date = normalized.slice(0, 10);
  const time = normalized.slice(11, 16);

  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) {
    return raw;
  }

  if (/^\d{2}:\d{2}$/.test(time)) {
    return `${date} ${time}`;
  }

  return date;
}

function getItemTagValue(item: ItemInfo, type: string) {
  return (
    item.tagList
      ?.map((tag) => ({
        type: tag.type,
        value: (tag.value ?? tag.name ?? "").trim(),
      }))
      .find((tag) => tag.type === type && tag.value)?.value ?? ""
  );
}

export default function ItemDetailPage() {
  const { t } = useTranslation();
  const { itemId } = useParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { isAuthenticated } = useAuth();
  const id = Number(itemId);
  const [editOpen, setEditOpen] = useState(false);
  const [editMounted, setEditMounted] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  const [syncMounted, setSyncMounted] = useState(false);
  const [descExpanded, setDescExpanded] = useState(false);
  const [descOverflow, setDescOverflow] = useState(false);
  const descRef = useRef<HTMLDivElement>(null);

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ["item", id],
    queryFn: ({ signal }) => queryItem(id, undefined, signal),
    enabled: id > 0,
  });

  const item: ItemInfo | undefined = data?.success ? data.data : undefined;
  const { isFavi: faviState, faviLoading, toggleFavorite } = useItemFavorite(id, item?.isFavi, (_itemId, next) => {
    toast.success(t(next ? "toast.favoriteAdded" : "toast.favoriteRemoved"));
  });
  const referenceId =
    typeof item?.reference_id === "number" &&
    Number.isSafeInteger(item.reference_id) &&
    item.reference_id > 0
      ? item.reference_id
      : null;
  const isSelfReference = referenceId === id;
  const referenceQuery = useQuery({
    queryKey: ["item-detail-reference", referenceId],
    queryFn: async ({ signal }): Promise<ItemInfo | null> => {
      const result = await queryItem(referenceId!, { noTrack: "1" }, signal);
      if (result.success && result.data) return result.data;
      if (Number(result.errorCode) === 404) return null;
      throw new Error(result.message || "api unreachable");
    },
    enabled: referenceId !== null && !isSelfReference,
    staleTime: 30_000,
  });

  usePageTitle(item?.title ?? t('breadcrumb.itemDetail'), item?.title);

  useLayoutEffect(() => {
    getItemsScrollContainer()?.scrollTo({ top: 0, behavior: "auto" });
    window.scrollTo({ top: 0, behavior: "auto" });
  }, [id]);

  useLayoutEffect(() => {
    setDescExpanded(false);
    setDescOverflow(false);
  }, [item?.id]);

  useLayoutEffect(() => {
    const el = descRef.current;
    if (!el || descExpanded) return;

    const measure = () => {
      setDescOverflow(el.scrollHeight > el.clientHeight + 1);
    };

    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [item?.content, descExpanded]);

  if (isLoading) {
    return (
      <div className="space-y-6 animate-fade-in">
        <div className="flex items-center gap-2">
          <Skeleton className="h-8 w-8 rounded-lg" />
          <Skeleton className="h-8 w-48 rounded-lg" />
        </div>
        <div className="space-y-4">
          <Skeleton className="h-10 w-2/3 rounded-lg" />
          <Skeleton className="h-4 w-1/3 rounded-md" />
          <div className="flex gap-2">
            <Skeleton className="h-6 w-16 rounded-full" />
            <Skeleton className="h-6 w-16 rounded-full" />
            <Skeleton className="h-6 w-16 rounded-full" />
          </div>
          <Skeleton className="aspect-video w-full max-w-3xl rounded-xl" />
        </div>
      </div>
    );
  }

  if (isError || !data?.success || !item) {
    if (isAuthenticated) {
      return (
        <ErrorState
          title={t("itemDetail.notFoundTitle")}
          description={t("itemDetail.notFoundDescription")}
          showLogin={false}
          onRetry={() => refetch()}
        />
      );
    }
    return <ErrorState onRetry={() => refetch()} />;
  }

  const handleOpenFolder = async () => {
    const path = [item.base, item.category, item.subcategory, item.name]
      .filter(Boolean)
      .join("/");
    try {
      const res = await openFolder(path);
      if (res.success) toast.success(t("toast.openFolderSuccess"));
      else toast.error(res.message ?? t("toast.openFolderFailed"));
    } catch {
      toast.error(t("toast.apiUnreachable"));
    }
  };

  const syncBase = (item.base ?? "").trim() || getItemTagValue(item, "base");
  const syncCategory =
    (item.category ?? "").trim() || getItemTagValue(item, "category");
  const syncName = (item.name ?? "").trim();
  const canSync = Boolean(syncBase && syncName);
  const updatedAt = formatUpdatedAt(item.updated_at);
  const referenceItem = isSelfReference ? item : referenceQuery.data;
  const referenceNotFound =
    !isSelfReference && referenceQuery.isSuccess && referenceQuery.data === null;
  const copyReferenceName = async (name: string) => {
    if (await copyToClipboard(name)) toast.success(t("toast.copied"));
    else toast.error(t("toast.operationFailed"));
  };

  let imgList1 = item.imgList1 ?? [];
  const imgList2 = item.imgList2 ?? [];
  const thumbnail = item.thumbnail?.trim();
  if (!item.imgList?.length && !imgList1.length && !imgList2.length && thumbnail) {
    // Keep the thumbnail fallback local to the detail page's display data.
    imgList1 = [
      {
        imgIndex: 0,
        value: thumbnail,
        width: (item.thumbnailW ?? 0) > 0 ? item.thumbnailW : undefined,
        height: (item.thumbnailH ?? 0) > 0 ? item.thumbnailH : undefined,
      },
    ];
  }

  const imageUrl = (img: { value?: string; name?: string }) =>
    resolveUrl(
      item.base ?? "",
      item.category ?? "",
      item.subcategory ?? "",
      item.name ?? "",
      img.value ?? img.name ?? "",
    );

  return (
    <div className="space-y-8 animate-fade-in-up">
      {/* Back Button & Actions Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-3 min-w-0">
          <Button
            variant="outline"
            size="icon"
            onClick={() => navigate(-1)}
            className="h-8 w-8 shrink-0"
            title={t("common.back")}
          >
            <ChevronLeft className="size-4" />
          </Button>
          <div className="text-xs text-zinc-500 dark:text-zinc-400 font-medium truncate min-w-0">
            {item.base && (
              <Link
                to={resolveTagUrl("base", item.base)}
                className="hover:text-foreground transition-colors"
              >
                {item.base}
              </Link>
            )}
            {item.category && (
              <>
                <span className="text-zinc-300 dark:text-zinc-700 mx-1.5">/</span>
                <span>{item.category}</span>
              </>
            )}
            {item.subcategory && (
              <>
                <span className="text-zinc-300 dark:text-zinc-700 mx-1.5">/</span>
                <span>{item.subcategory}</span>
              </>
            )}
            {item.name && (
              <>
                <span className="text-zinc-300 dark:text-zinc-700 mx-1.5">/</span>
                <span>{item.name}</span>
              </>
            )}
          </div>
        </div>

        <PageActions className="gap-2 shrink-0">
          <Button
            variant="outline"
            size="icon"
            onClick={() => { void toggleFavorite(); }}
            disabled={faviLoading}
            aria-pressed={faviState}
            className="h-9 w-9 text-muted-foreground hover:text-destructive hover:bg-destructive/5"
            aria-label={
              faviState ? t("action.unfavorite") : t("action.favorite")
            }
          >
            {faviLoading ? <Loader2 className="size-4 animate-spin" /> : <Heart
              className={`size-4 transition-transform duration-200 active:scale-125 ${faviState ? "fill-destructive text-destructive" : ""}`}
            />}
          </Button>
          <PageActionButton
            variant="outline"
            icon={<FolderOpen className="size-4" />}
            label={t("action.openFolder")}
            onClick={handleOpenFolder}
            className="h-9 text-xs font-medium"
          />
          <PageActionButton
            variant="outline"
            icon={<RefreshCw className="size-4" />}
            label={t("action.sync")}
            onClick={() => {
              if (!canSync) {
                toast.error(t("toast.operationFailed"));
                return;
              }
              setSyncMounted(true);
              setSyncOpen(true);
            }}
            disabled={!canSync}
            className="h-9 text-xs font-medium"
          />
          <PageActionButton
            icon={<Pencil className="size-4" />}
            label={t("action.edit")}
            onClick={() => {
              setEditMounted(true);
              setEditOpen(true);
            }}
            className="h-9 text-xs font-medium"
          />
        </PageActions>
      </div>

      {/* Main Title Section */}
      <div className="space-y-3">
        {item.title && (
          <h1 className="text-2xl sm:text-3xl font-semibold tracking-tight text-zinc-900 dark:text-zinc-50 leading-tight">
            {item.title}
          </h1>
        )}
        {(item.date || updatedAt || item.extra || item.isMatched === true) && (
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 text-xs text-muted-foreground font-medium">
            {item.date && (
              <span className="flex items-center gap-1.5">
                <Calendar className="size-3.5 text-zinc-400" />
                {t("common.publishedOn", {
                  date: String(item.date).slice(0, 10),
                })}
              </span>
            )}
            {updatedAt && (
              <span className="flex items-center gap-1.5">
                <RefreshCw className="size-3.5 text-zinc-400" />
                {t("common.updatedAt", { date: updatedAt })}
              </span>
            )}
            {item.extra && (
              <Badge
                variant="secondary"
                className="gap-1 px-2 py-0.5 font-medium text-muted-foreground"
              >
                <Clock className="size-3 opacity-70" />
                {item.extra}
              </Badge>
            )}
            <LocalFolderMatchBadge isMatched={item.isMatched} compact />
          </div>
        )}
        {referenceId !== null && (
          <div className="min-w-0 space-y-3">
            <div className="flex items-center gap-2 text-xs font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">
              <Link2 className="size-4" aria-hidden="true" />
              <span>{t("itemDetail.reference.label")}</span>
            </div>
            <Card className="w-full min-w-0 border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl gap-3 px-3 py-1">
              <CardContent className="min-w-0 space-y-1.5 px-3 py-3">
                {referenceItem ? (
                  <ReferenceItemSummary item={toReferenceItem(referenceItem)} id={referenceId}
                    className="w-full min-w-0 max-w-none" onNavigate={() => undefined} onCopy={copyReferenceName} />
                ) : referenceNotFound || referenceQuery.isError ? (
                  <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs font-medium text-muted-foreground">
                    {referenceNotFound ? <span>#{referenceId}</span> : <Link to={`/items/${referenceId}`}
                      className="text-foreground underline-offset-4 transition-colors hover:text-primary hover:underline">#{referenceId}</Link>}
                    <span role="status" className={referenceQuery.isError ? "text-destructive" : undefined}>
                      {t(referenceNotFound ? "itemDetail.reference.notFound" : "itemDetail.reference.loadFailed")}
                    </span>
                  </div>
                ) : (
                  <div role="status" aria-label={t("common.loading")}
                    className="grid w-full grid-cols-[96px_minmax(0,1fr)] items-start gap-x-3 gap-y-1 py-1">
                    <Skeleton className="h-16 w-24 rounded-lg" />
                    <div className="min-w-0 space-y-1.5">
                      <Skeleton className="h-5 w-full" />
                      <Skeleton className="h-5 w-24" />
                    </div>
                    <Skeleton className="col-span-2 h-5 w-36" />
                  </div>
                )}
                {referenceItem && !isSelfReference && referenceQuery.isError && (
                  <p role="status" className="text-xs text-destructive">{t("itemDetail.reference.loadFailed")}</p>
                )}
              </CardContent>
            </Card>
          </div>
        )}
      </div>

      {/* Text Content Description */}
      {item.content && (
        <div className="space-y-3">
          <div className="flex items-center gap-2 text-xs font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">
            <AlignLeft className="size-4" />
            <span>{t("itemDetail.section.description")}</span>
          </div>
          <Card className="border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl gap-3 px-3 py-1">
            <CardContent className="px-3 py-3">
              <div
                ref={descRef}
                className={cn(
                  "prose prose-content dark:prose-invert max-w-none text-sm text-zinc-700 dark:text-zinc-300 leading-relaxed whitespace-pre-wrap break-words",
                  !descExpanded && "line-clamp-3",
                )}
              >
                {item.content}
              </div>
              {(descOverflow || descExpanded) && (
                <div className="mt-1 flex justify-end">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-8 px-2 text-xs text-muted-foreground hover:text-foreground"
                    onClick={() => setDescExpanded((v) => !v)}
                  >
                    {descExpanded
                      ? t("itemDetail.description.collapse")
                      : t("itemDetail.description.expand")}
                  </Button>
                </div>
              )}
            </CardContent>
          </Card>
        </div>
      )}

      {/* Tags Grid */}
      {(item.tagList ?? []).length > 0 && (
        <div className="flex flex-wrap items-center gap-2 pt-1">
          {(item.tagList ?? []).map((tag, i) => {
            const tagName =
              (tag as { value?: string; name?: string }).value ??
              (tag as { name?: string }).name ??
              "";
            if (tag.type === "base") {
              const avatarUrl = item.avatarSrc
                ? `${CONFIG.apiUrl}${item.avatarSrc}`
                : undefined;
              return (
                <Link
                  key={i}
                  to={resolveTagUrl("base", tagName)}
                  title={tagName}
                  className="shrink-0 cursor-pointer rounded-full transition-transform duration-200 hover:scale-105"
                >
                  <Avatar className="h-7 w-7 ring-2 ring-background shadow-sm">
                    {avatarUrl && (
                      <AvatarImage src={avatarUrl} alt={item.avatar ?? tagName} />
                    )}
                    <AvatarFallback
                      className="text-[10px] font-semibold text-white"
                      style={{ backgroundColor: resolveBaseColor(tagName) }}
                    >
                      {item.avatar ?? tagName.slice(0, 3).toUpperCase()}
                    </AvatarFallback>
                  </Avatar>
                </Link>
              );
            }
            return (
              <CopyableBadge
                copyText={tagName}
                key={i}
                variant="secondary"
                className={`cursor-pointer text-xs px-3 py-1 rounded-md border-none transition-all duration-200 hover:scale-[1.02] ${resolveTagColor(tag.type ?? "tag", tag.index ?? i)}`}
              >
                <Link to={resolveTagUrl(tag.type ?? "tag", tagName)}><Tag className="size-3 mr-1 opacity-70" />{tagName}</Link>
              </CopyableBadge>
            );
          })}
        </div>
      )}

      <Separator className="opacity-40" />

      {/* Media & Content Area */}
      <div className="space-y-8">
        {Boolean(item.trailer || item.videoList?.length) && (
          <Suspense
            fallback={
              <Skeleton
                className={cn(
                  "mx-auto aspect-video w-full rounded-xl",
                  item.videoList?.length ? "max-w-6xl" : "max-w-3xl",
                )}
              />
            }
          >
            <ItemVideoPlayer key={item.id} item={item} />
          </Suspense>
        )}

        {/* Image Gallery 1 (Lightbox Grid) */}
        {imgList1.length > 0 && (
          <div className="space-y-3 flex flex-col items-center">
            <div className="flex items-center gap-2 text-xs font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider w-full justify-center">
              <ImageIcon className="size-4" />
              <span>{t("itemDetail.section.gallery")}</span>
            </div>
            <div className="w-full">
              <Gallery options={PHOTOSWIPE_DETAIL_OPTIONS} onBeforeOpen={attachPreviewHistory}>
                <div className="flex flex-wrap justify-center gap-4 w-full">
                  {imgList1.map((img, i) => {
                    const src = imageUrl(img);
                    return (
                      <PsItem
                        key={img.imgIndex ?? i}
                        original={src}
                        thumbnail={src}
                        width={img.width ?? img.w ?? 1200}
                        height={img.height ?? img.h ?? 800}
                      >
                        {({ ref, open }) => (
                          <div
                            className="overflow-hidden rounded-xl border border-border/40 bg-muted shadow-sm transition-shadow duration-300 hover:shadow-md cursor-pointer max-w-full"
                            onClick={open}
                            onKeyDown={(e) => {
                              if (e.key === "Enter") {
                                e.preventDefault();
                                (e.currentTarget as HTMLElement).click();
                              }
                            }}
                            role="button"
                            tabIndex={0}
                          >
                            <img
                              ref={
                                ref as unknown as React.Ref<HTMLImageElement>
                              }
                              src={src}
                              alt=""
                              className="w-auto max-w-full object-contain"
                              loading="lazy"
                            />
                          </div>
                        )}
                      </PsItem>
                    );
                  })}
                </div>
              </Gallery>
            </div>
          </div>
        )}

        {/* Image Gallery 2 (Masonry Columns) */}
        {imgList2.length > 0 && (
          <div className="space-y-3">
            <div className="flex items-center gap-2 text-xs font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider justify-center">
              <ImageIcon className="size-4" />
              <span>{t("itemDetail.section.detailImages")}</span>
            </div>
            <MasonryGallery images={imgList2} imageUrl={imageUrl} />
          </div>
        )}
      </div>

      {editMounted && (
        <Suspense fallback={null}>
          <EditItemSheet
            itemId={id}
            open={editOpen}
            onOpenChange={setEditOpen}
            onSaved={() => {
              void queryClient.invalidateQueries({ queryKey: ["item-detail-reference"] });
              void refetch();
            }}
            onDeleted={() => navigate("/items")}
          />
        </Suspense>
      )}
      {syncMounted && (
        <Suspense fallback={null}>
          <ConsoleDialog
            open={syncOpen}
            onOpenChange={setSyncOpen}
            syncTarget={
              canSync
                ? {
                    base: syncBase,
                    category: syncCategory,
                    item: syncName,
                  }
                : undefined
            }
          />
        </Suspense>
      )}
    </div>
  );
}
