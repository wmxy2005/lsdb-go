import { transferDownloadUrl, type TransferFileOffer } from '@/api/transfer';
import { Monitor, MonitorSmartphone, Smartphone, Tablet, type LucideIcon } from 'lucide-react';

/** Icon for a device category (mobile/tablet/desktop), with a generic fallback. */
export function deviceKindIcon(kind?: string): LucideIcon {
  switch (kind) {
    case 'mobile':
      return Smartphone;
    case 'tablet':
      return Tablet;
    case 'desktop':
      return Monitor;
    default:
      return MonitorSmartphone;
  }
}

/** navigator.clipboard.readText only exists in a secure context (HTTPS / localhost). */
export function canReadClipboard(): boolean {
  return typeof navigator !== 'undefined' && typeof navigator.clipboard?.readText === 'function';
}

export function canReadClipboardImage(): boolean {
  return typeof navigator !== 'undefined' && typeof navigator.clipboard?.read === 'function';
}

export function canWriteClipboardImage(): boolean {
  return (
    typeof navigator !== 'undefined' &&
    typeof navigator.clipboard?.write === 'function' &&
    typeof ClipboardItem !== 'undefined'
  );
}

export async function readClipboard(): Promise<string | null> {
  try {
    if (navigator.clipboard?.readText) return await navigator.clipboard.readText();
  } catch {
    /* ignore */
  }
  return null;
}

export type ClipboardImageReadResult =
  | { ok: true; file: File }
  | { ok: false; reason: 'unsupported' | 'empty' | 'denied' };

export async function readClipboardImage(): Promise<ClipboardImageReadResult> {
  if (!canReadClipboardImage()) return { ok: false, reason: 'unsupported' };
  try {
    const items = await navigator.clipboard.read();
    for (const item of items) {
      const type = item.types.find((nextType) => nextType.startsWith('image/'));
      if (!type) continue;
      const blob = await item.getType(type);
      const ext = imageExtension(type);
      return {
        ok: true,
        file: new File([blob], `clipboard-${Date.now()}.${ext}`, { type }),
      };
    }
    return { ok: false, reason: 'empty' };
  } catch {
    return { ok: false, reason: 'denied' };
  }
}

function imageExtension(mime: string): string {
  switch (mime.toLowerCase()) {
    case 'image/jpeg':
    case 'image/jpg':
      return 'jpg';
    case 'image/gif':
      return 'gif';
    case 'image/webp':
      return 'webp';
    case 'image/bmp':
      return 'bmp';
    default:
      return 'png';
  }
}

/**
 * Copy text, preferring the async Clipboard API but falling back to the legacy
 * execCommand path so it still works on insecure http:// LAN origins where
 * navigator.clipboard is undefined.
 */
export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    /* fall through to execCommand */
  }
  try {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    document.body.appendChild(textarea);
    textarea.focus();
    textarea.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(textarea);
    return ok;
  } catch {
    return false;
  }
}

export function triggerDownload(offer: TransferFileOffer): void {
  const anchor = document.createElement('a');
  anchor.href = transferDownloadUrl(offer.transferId);
  anchor.download = offer.name;
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);
}

export async function fetchTransferBlob(offer: TransferFileOffer): Promise<Blob> {
  const response = await fetch(transferDownloadUrl(offer.transferId), { credentials: 'include' });
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return response.blob();
}

const IMAGE_EXTENSION = /\.(png|jpe?g|gif|webp|bmp|avif|ico|svg)$/i;
const VIDEO_EXTENSION = /\.(mp4|webm|mov|mkv|avi|m4v|ogv|3gp)$/i;

/** True when a received file looks like a displayable image (by mime, else name). */
export function isImageOffer(offer: TransferFileOffer): boolean {
  if (offer.mime?.toLowerCase().startsWith('image/')) return true;
  return IMAGE_EXTENSION.test(offer.name);
}

/** True when a received file looks like a playable video (by mime, else name). */
export function isVideoOffer(offer: TransferFileOffer): boolean {
  if (offer.mime?.toLowerCase().startsWith('video/')) return true;
  return VIDEO_EXTENSION.test(offer.name);
}

/** True when a locally selected File looks like a displayable image. */
export function isImageFile(file: File): boolean {
  if (file.type?.toLowerCase().startsWith('image/')) return true;
  return IMAGE_EXTENSION.test(file.name);
}

/**
 * Copy an image file to the clipboard. The async Clipboard API only reliably
 * accepts image/png across browsers, so JPEG/WebP/etc. are re-encoded to PNG via
 * a canvas first. Returns false if the browser can't write images (e.g. insecure
 * http:// LAN origin) or the decode/encode fails.
 */
export async function copyImageOfferToClipboard(offer: TransferFileOffer): Promise<boolean> {
  if (!canWriteClipboardImage()) return false;
  try {
    const downloaded = await fetchTransferBlob(offer);
    const png = await blobToPngBlob(downloaded, offer.mime);
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': png })]);
    return true;
  } catch {
    return false;
  }
}

/** Re-encode any image blob to PNG, returning it unchanged when already PNG. */
async function blobToPngBlob(blob: Blob, mimeHint?: string): Promise<Blob> {
  if ((blob.type || mimeHint || '').toLowerCase() === 'image/png') return blob;
  const url = URL.createObjectURL(blob);
  try {
    const image = await loadImageElement(url);
    const width = image.naturalWidth || image.width;
    const height = image.naturalHeight || image.height;
    if (!width || !height) throw new Error('image has no intrinsic size');
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('canvas 2d context unavailable');
    ctx.drawImage(image, 0, 0);
    return await new Promise<Blob>((resolve, reject) => {
      canvas.toBlob((out) => (out ? resolve(out) : reject(new Error('canvas toBlob failed'))), 'image/png');
    });
  } finally {
    URL.revokeObjectURL(url);
  }
}

function loadImageElement(src: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image();
    image.onload = () => resolve(image);
    image.onerror = () => reject(new Error('image decode failed'));
    image.src = src;
  });
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes < 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const index = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
  const value = bytes / 1024 ** index;
  return `${value.toFixed(index === 0 ? 0 : 1)} ${units[index]}`;
}

export type DeviceKind = 'mobile' | 'tablet' | 'desktop';

/** Best-effort device category from the user agent, used to pick a list icon. */
export function detectDeviceKind(): DeviceKind {
  const ua = navigator.userAgent;
  if (isLikelyIPadOSDesktopUA(ua)) return 'tablet';
  if (/iPad|Android(?!.*Mobile)|Tablet|PlayBook|Silk/i.test(ua)) return 'tablet';
  if (/Mobi|iPhone|iPod|Android.*Mobile|Windows Phone/i.test(ua)) return 'mobile';
  const uaData = (navigator as Navigator & { userAgentData?: { mobile?: boolean } }).userAgentData;
  if (uaData?.mobile === true) return 'mobile';
  return 'desktop';
}

function isLikelyIPadOSDesktopUA(ua: string): boolean {
  return /Macintosh|Mac OS X/.test(ua) && navigator.maxTouchPoints > 1;
}

/** Browser + major version from the UA, e.g. "Chrome 120". */
function browserLabel(ua: string): string {
  // Order matters: Edge/Opera UAs also contain "Chrome"; Chrome contains "Safari".
  const edge = ua.match(/Edg\/(\d+)/);
  if (edge) return `Edge ${edge[1]}`;
  const opera = ua.match(/OPR\/(\d+)/) ?? ua.match(/Opera\/(\d+)/);
  if (opera) return `Opera ${opera[1]}`;
  const firefox = ua.match(/Firefox\/(\d+)/);
  if (firefox) return `Firefox ${firefox[1]}`;
  const chrome = ua.match(/Chrome\/(\d+)/);
  if (chrome) return `Chrome ${chrome[1]}`;
  if (/Safari\//.test(ua)) {
    const version = ua.match(/Version\/(\d+)/);
    return version ? `Safari ${version[1]}` : 'Safari';
  }
  return '';
}

/** OS + version from the UA, e.g. "Android 14" / "iOS 17.0" / "Windows". */
function osLabel(ua: string): string {
  const android = ua.match(/Android (\d+(?:\.\d+)?)/);
  if (android) return `Android ${android[1]}`;
  if (isLikelyIPadOSDesktopUA(ua)) return 'iPadOS';
  if (/iPhone|iPad|iPod/.test(ua)) {
    const version = ua.match(/OS (\d+)_(\d+)/);
    return version ? `iOS ${version[1]}.${version[2]}` : 'iOS';
  }
  if (/CrOS/.test(ua)) return 'Chrome OS';
  // UA reports "Windows NT 10.0" for both 10 and 11 — can't distinguish over http.
  if (/Windows NT/.test(ua)) return 'Windows';
  if (/Mac OS X|Macintosh/.test(ua)) return 'macOS';
  if (/Linux/.test(ua)) return 'Linux';
  return '';
}

/**
 * A detailed default name parsed from navigator.userAgent, e.g.
 * "Chrome 120 · Android 14" or "Chrome 120 · Windows". Parses the UA string
 * directly so it works over http LAN.
 */
export function detectDeviceName(): string {
  const ua = navigator.userAgent || '';
  const name = [browserLabel(ua), osLabel(ua)].filter(Boolean).join(' · ')
    || navigator.platform
    || 'Device';
  // Keep within the rename input's maxLength (40); avoid a dangling separator.
  return name.length > 40 ? name.slice(0, 40).replace(/\s*·?\s*$/, '').trim() : name;
}
