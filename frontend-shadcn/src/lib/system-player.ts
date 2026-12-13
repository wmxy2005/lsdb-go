import type { ItemInfo, VideoFile } from '@/api/types';
import type { SystemPlayTarget } from '@/api/system-player';

const VIDEO_EXTENSION = /\.(mp4|webm|mov|mkv|avi|m4v|wmv|flv|mpg|mpeg|ts|mts|m2ts|ogv|3gp)$/i;

function safeRelativePath(value: string) {
  const path = value.replaceAll('\\', '/');
  return !!path && path !== '.' && !path.startsWith('/') && !/[:\0]/.test(path) && !path.split('/').includes('..');
}

export function shouldCheckSystemPlayer(item: Pick<ItemInfo, 'videoList'>, authenticated: boolean) {
  return authenticated && !!item.videoList?.length;
}

export function canUseSystemPlayer(item: Pick<ItemInfo, 'videoList'>, authenticated: boolean, available: boolean) {
  return shouldCheckSystemPlayer(item, authenticated) && available;
}

export function systemPlayTarget(item: Pick<ItemInfo, 'id' | 'trailer'>, video: VideoFile, apiUrl: string, origin: string): SystemPlayTarget | null {
  try {
    const api = new URL(apiUrl || '/', origin);
    const url = new URL(video.url.startsWith('/api/') ? `${apiUrl}${video.url}` : video.url, origin);
    if (url.origin !== api.origin || !item.id || !Number.isSafeInteger(item.id) || item.id <= 0) return null;
    const prefix = api.pathname.replace(/\/$/, '');
    if (url.pathname === `${prefix}/api/matched-video`) {
      const itemId = url.searchParams.get('itemId') ?? '';
      const root = url.searchParams.get('root') ?? '';
      const folder = url.searchParams.get('folder') ?? '';
      const filename = url.searchParams.get('filename') ?? '';
      if (!/^[1-9]\d*$/.test(itemId) || Number(itemId) !== item.id || !/^(0|[1-9]\d*)$/.test(root) || !Number.isSafeInteger(Number(root))) return null;
      if (!safeRelativePath(folder) || !safeRelativePath(filename) || !VIDEO_EXTENSION.test(filename)) return null;
      return { source: 'matched', root: Number(root), folder, filename };
    }
    if (url.pathname === `${prefix}/api/resource` && item.trailer && url.searchParams.get('filename') === item.trailer && safeRelativePath(item.trailer) && VIDEO_EXTENSION.test(item.trailer)) {
      return { source: 'trailer' };
    }
  } catch { /* An invalid or external URL cannot launch a server-side player. */ }
  return null;
}
