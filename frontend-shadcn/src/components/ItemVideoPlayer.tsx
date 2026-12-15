import { getToken } from "@/api/client";
import type { ItemInfo, VideoFile } from "@/api/types";
import { getSystemPlayerAvailability, playSystemVideo, type SystemPlayTarget } from "@/api/system-player";
import { Button } from "@/components/ui/button";
import { PlaylistNavigation } from "@/components/PlaylistNavigation";
import { CONFIG } from "@/constants";
import { useAuth } from "@/hooks/use-auth";
import { apiErrorMessage } from "@/lib/api-error";
import { guardHistoryBack } from "@/lib/history-guard";
import { canUseSystemPlayer, shouldCheckSystemPlayer, systemPlayTarget } from "@/lib/system-player";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { resolveUrl } from "@/lib/resource-url";
import { cn } from "@/lib/utils";
import { Film, Loader2, Play } from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import Player from "xgplayer";
import "xgplayer/dist/index.min.css";

function PotPlayerIcon({ className }: { className?: string }) {
  const playPath = "M8.65 7.68c0-.66.72-1.06 1.28-.72l6.94 4.32a.85.85 0 0 1 0 1.44l-6.94 4.32c-.56.34-1.28-.06-1.28-.72V7.68Z";
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      className={cn("shrink-0", className)}
    >
      <circle cx="12" cy="12" r="11.5" fill="#F8D714" />
      <path d={playPath} fill="#000" fillOpacity="0.12" transform="translate(0 0.45)" />
      <path d={playPath} fill="#FFFFFF" />
    </svg>
  );
}

function playbackUrl(video: VideoFile) {
  const url = new URL(`${CONFIG.apiUrl}${video.url}`, window.location.origin);
  if (url.pathname.endsWith("/api/matched-video")) {
    const token = getToken();
    if (token) url.searchParams.set("token", token);
  }
  return url.toString();
}

export function ItemVideoPlayer({ item }: { item: ItemInfo }) {
  const { t } = useTranslation();
  const { isAuthenticated, user } = useAuth();
  const queryClient = useQueryClient();
  const availabilityKey = ['system-player-availability', user?.id, CONFIG.apiUrl];
  const availability = useQuery({ queryKey: availabilityKey, queryFn: getSystemPlayerAvailability, enabled: shouldCheckSystemPlayer(item, isAuthenticated) });
  const systemPlayerAvailable = canUseSystemPlayer(item, isAuthenticated, !availability.isError && !availability.isFetching && availability.data?.available === true);
  const [systemPlaying, setSystemPlaying] = useState<string | null>(null);
  const systemPlayingRef = useRef(false);
  const mountedRef = useRef(false);
  useEffect(() => { mountedRef.current = true; return () => { mountedRef.current = false; }; }, []);
  const playlistTitleId = useId();
  const videos = useMemo(() => {
    const list: VideoFile[] = [];
    if (item.trailer) {
      list.push({
        name: t("itemDetail.video.trailer"),
        url: resolveUrl(item.base ?? "", item.category ?? "", item.subcategory ?? "", item.name ?? "", item.trailer),
      });
    }
    list.push(...(item.videoList ?? []));
    return list;
  }, [item.trailer, item.base, item.category, item.subcategory, item.name, item.videoList, t]);
  const firstUrl = videos[0]?.url ?? "";
  const [selectedUrl, setSelectedUrl] = useState(firstUrl);
  const currentUrl = videos.some((video) => video.url === selectedUrl) ? selectedUrl : firstUrl;
  const navigationStateRef = useRef({ videos, currentUrl });
  navigationStateRef.current = { videos, currentUrl };
  const navigationRef = useRef<PlaylistNavigation | null>(null);
  const navigationActionRef = useRef<(direction: number) => void>(() => {});
  const navigationLabelsRef = useRef({ previous: "", next: "" });
  navigationLabelsRef.current = {
    previous: t("itemDetail.video.previous"), next: t("itemDetail.video.next"),
  };
  const mountRef = useRef<HTMLDivElement>(null);
  const playerRef = useRef<Player | null>(null);
  const switchRef = useRef(0);
  const reportedErrorRef = useRef(-1);
  const errorMessageRef = useRef("");
  errorMessageRef.current = t("itemDetail.video.playbackFailed");
  const poster = item.videoThumbnail
    ? resolveUrl(item.base ?? "", item.category ?? "", item.subcategory ?? "", item.name ?? "", item.videoThumbnail)
    : "";

  const reportError = () => {
    if (reportedErrorRef.current === switchRef.current) return;
    reportedErrorRef.current = switchRef.current;
    toast.error(errorMessageRef.current);
  };

  const syncNavigation = () => {
    const state = navigationStateRef.current;
    navigationRef.current?.update({
      count: state.videos.length,
      index: state.videos.findIndex((video) => video.url === state.currentUrl),
      previousLabel: navigationLabelsRef.current.previous,
      nextLabel: navigationLabelsRef.current.next,
    });
  };

  useEffect(() => {
    const mountEl = mountRef.current;
    if (!firstUrl || !mountEl) return;
    setSelectedUrl(firstUrl);
    navigationStateRef.current.currentUrl = firstUrl;
    switchRef.current++;
    let placeholder: Comment | null = null;
    let releaseFullscreenHistory: (() => void) | null = null;

    const restoreMount = () => {
      if (placeholder?.parentNode) {
        placeholder.parentNode.insertBefore(mountEl, placeholder);
        placeholder.remove();
      }
      placeholder = null;
      document.body.classList.remove("item-detail-player-fs");
    };
    const onCssFullscreenChange = (payload: unknown) => {
      const data = payload as { isCssFullScreen?: boolean; isFullScreen?: boolean } | undefined;
      const fullscreen = typeof payload === "boolean"
        ? payload
        : data?.isCssFullScreen ?? data?.isFullScreen ?? false;
      if (!fullscreen) {
        restoreMount();
        releaseFullscreenHistory?.();
        releaseFullscreenHistory = null;
        return;
      }
      const parent = mountEl.parentNode;
      if (parent && parent !== document.body) {
        placeholder = document.createComment("player-placeholder");
        parent.insertBefore(placeholder, mountEl);
        document.body.appendChild(mountEl);
      }
      document.body.classList.add("item-detail-player-fs");
      if (!releaseFullscreenHistory) {
        releaseFullscreenHistory = guardHistoryBack(() => player.exitCssFullscreen());
      }
    };

    const player = new Player({
      el: mountEl,
      fluid: true,
      volume: 0.2,
      poster,
      url: playbackUrl({ name: "", url: firstUrl }),
      autoplay: false,
      fullscreen: { target: mountEl },
      cssFullscreen: { target: mountEl },
    });
    playerRef.current = player;
    navigationRef.current = player.registerPlugin(PlaylistNavigation, {
      onPrevious: () => navigationActionRef.current(-1),
      onNext: () => navigationActionRef.current(1),
    }) ?? null;
    syncNavigation();
    player.on("cssFullscreen_change", onCssFullscreenChange);
    player.on("error", reportError);

    return () => {
      switchRef.current++;
      player.off("cssFullscreen_change", onCssFullscreenChange);
      player.off("error", reportError);
      releaseFullscreenHistory?.();
      releaseFullscreenHistory = null;
      restoreMount();
      player.pause();
      player.destroy();
      playerRef.current = null;
      navigationRef.current = null;
      mountEl.classList.remove("xgplayer-fullscreen-parent", "xgplayer-is-cssfullscreen");
      document.body.classList.remove("xgplayer-fullscreen-parent", "xgplayer-is-cssfullscreen");
    };
  }, [firstUrl, poster]);

  useEffect(() => {
    syncNavigation();
  }, [videos, currentUrl, t]);

  // A refetch may remove the currently selected file. Return to the first source
  // instead of leaving the player attached to a URL no longer in the list.
  useEffect(() => {
    const player = playerRef.current;
    if (!player || currentUrl === selectedUrl) return;
    switchRef.current++;
    setSelectedUrl(currentUrl);
    player.pause();
    const url = playbackUrl({ name: "", url: currentUrl });
    player.config.url = url;
    player.src = url;
  }, [currentUrl, selectedUrl]);

  const selectVideo = (video: VideoFile) => {
    const player = playerRef.current;
    if (!player) return;
    const request = ++switchRef.current;
    const previousUrl = navigationStateRef.current.currentUrl;
    navigationStateRef.current.currentUrl = video.url;
    setSelectedUrl(video.url);
    syncNavigation();
    const stillCurrent = () => playerRef.current === player && switchRef.current === request;
    const play = () => {
      if (!stillCurrent()) return;
      Promise.resolve(player.play()).catch(() => {
        if (stillCurrent()) reportError();
      });
    };
    if (video.url === previousUrl) {
      play();
      return;
    }
    const url = playbackUrl(video);
    // switchURL preserves the previous time by default. Reset it before and
    // after switching; config.url also handles selection before the first play.
    player.currentTime = 0;
    player.config.url = url;
    Promise.resolve(player.switchURL(url)).then(() => {
      if (!stillCurrent()) return;
      player.currentTime = 0;
      play();
    }).catch(() => {
      if (stillCurrent()) reportError();
    });
  };

  navigationActionRef.current = (direction) => {
    const state = navigationStateRef.current;
    const index = state.videos.findIndex((video) => video.url === state.currentUrl);
    const target = state.videos[index + direction];
    if (index >= 0 && target) selectVideo(target);
  };

  const playInSystemPlayer = async (video: VideoFile, target: SystemPlayTarget) => {
    if (!systemPlayerAvailable || systemPlayingRef.current || !item.id) return;
    systemPlayingRef.current = true;
    setSystemPlaying(video.url);
    const player = playerRef.current;
    const playback = switchRef.current;
    try {
      const result = await playSystemVideo(item.id, target);
      if (!mountedRef.current) return;
      if (!result.success || !result.data?.started) {
        if (Number(result.errorCode) === 403) queryClient.setQueryData(availabilityKey, { available: false });
        throw new Error(result.message || 'unable to start system player');
      }
      if (playerRef.current === player && switchRef.current === playback) player?.pause();
      toast.success(t('itemDetail.video.systemStarted'));
    } catch (error) {
      if (mountedRef.current) toast.error(apiErrorMessage(t, error instanceof Error ? error.message : undefined, 'itemDetail.video.systemFailed'));
    } finally {
      systemPlayingRef.current = false;
      if (mountedRef.current) setSystemPlaying(null);
    }
  };

  const hasPlaylist = Boolean(item.videoList?.length);
  if (!videos.length) return null;
  return (
    <div className={cn("mx-auto w-full space-y-3", hasPlaylist ? "max-w-6xl" : "max-w-3xl")}>
      <div className="flex items-center justify-center gap-2 text-xs font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">
        <Film className="size-4" />
        <span>{t("itemDetail.section.trailer")}</span>
      </div>
      <div className={cn(
        "overflow-hidden rounded-xl border border-border/40 shadow-lg",
        hasPlaylist && "grid lg:grid-cols-[minmax(0,1fr)_288px]",
      )}>
        <div className="min-w-0 bg-zinc-950">
          <div ref={mountRef} className="item-detail-player w-full aspect-video overflow-hidden bg-zinc-950" />
        </div>
        {hasPlaylist && (
          <aside className="relative h-64 min-h-0 border-t border-border/40 bg-muted/30 lg:h-auto lg:border-t-0 lg:border-l">
            <div className="absolute inset-0 flex min-h-0 flex-col">
              <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border/40 px-4">
                <span id={playlistTitleId} className="text-sm font-semibold">{t("itemDetail.video.list")}</span>
                <span className="rounded-md bg-muted px-2 py-0.5 text-xs tabular-nums text-muted-foreground">{videos.length}</span>
              </div>
              <div className="min-h-0 flex-1 space-y-1 overflow-y-auto overscroll-contain p-2" role="group" aria-labelledby={playlistTitleId}>
                {videos.map((video, index) => {
                  const selected = video.url === currentUrl;
                  const separator = video.name.lastIndexOf("/");
                  const filename = video.name.slice(separator + 1);
                  const folder = separator >= 0 ? video.name.slice(0, separator) : "";
                  const target = systemPlayerAvailable ? systemPlayTarget(item, video, CONFIG.apiUrl, window.location.origin) : null;
                  return (
                    <div key={video.url} className={cn("relative rounded-md", selected && "bg-primary/10 text-primary")}>
                      <Button variant="ghost"
                        className={cn(
                          "relative h-auto min-h-14 w-full min-w-0 justify-start gap-3 rounded-md px-3 py-2 text-left whitespace-normal",
                          target && "pr-12",
                          selected && "text-primary hover:bg-primary/15 hover:text-primary",
                        )}
                        aria-pressed={selected} title={video.name} onClick={() => selectVideo(video)}>
                        {selected && <span aria-hidden="true" className="absolute inset-y-2 left-0 w-0.5 rounded-full bg-primary" />}
                        <span aria-hidden="true" className="flex w-5 shrink-0 items-center justify-center text-xs tabular-nums text-muted-foreground">
                          {selected ? <Play className="size-3.5 fill-current text-primary" /> : index + 1}
                        </span>
                        <span className="min-w-0 flex-1 space-y-1">
                          <span className="line-clamp-2 text-sm leading-5 break-all">{filename}</span>
                          {folder && <span className="block truncate text-xs font-normal text-muted-foreground">{folder}</span>}
                        </span>
                      </Button>
                      {target && <Button size="icon" variant="ghost" className="absolute right-1.5 top-1/2 z-10 size-7 -translate-y-1/2 rounded-md hover:bg-primary/10 hover:text-primary" disabled={systemPlaying !== null}
                        aria-label={t('itemDetail.video.playSystem', { name: video.name })} title={t('itemDetail.video.playSystem', { name: video.name })}
                        onClick={(event) => { event.stopPropagation(); void playInSystemPlayer(video, target); }}>
                        {systemPlaying === video.url ? <Loader2 className="size-3.5 animate-spin" /> : <PotPlayerIcon className="size-3.5" />}
                      </Button>}
                    </div>
                  );
                })}
              </div>
            </div>
          </aside>
        )}
      </div>
    </div>
  );
}
