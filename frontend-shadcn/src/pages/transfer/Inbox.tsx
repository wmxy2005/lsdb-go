import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Switch } from '@/components/ui/switch';
import { transferDownloadUrl } from '@/api/transfer';
import type { TransferInboxItem } from '@/hooks/use-transfer';
import { openPhotoSwipeFromUrl } from '@/lib/photoswipe';
import { Copy, Download, File as FileIcon, FileDown, Image as ImageIcon, Inbox as InboxIcon, MessageSquareText, Trash2, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { copyImageOfferToClipboard, copyToClipboard, formatBytes, isImageOffer, triggerDownload } from './helpers';

const AUTO_DOWNLOAD_KEY = 'lsdb-transfer-auto-download';

type InboxProps = {
  items: TransferInboxItem[];
  onClear: () => void;
  onRemove: (id: string) => void;
};

function itemFiles(item: TransferInboxItem) {
  return item.files ?? (item.file ? [item.file] : []);
}

export function Inbox({ items, onClear, onRemove }: InboxProps) {
  const { t } = useTranslation();
  const [autoDownload, setAutoDownload] = useState(() => {
    try {
      return localStorage.getItem(AUTO_DOWNLOAD_KEY) === '1';
    } catch {
      return false;
    }
  });

  const seenRef = useRef<Set<string>>(new Set());
  const clipboardCopySeenRef = useRef<Set<string>>(new Set());
  const initedRef = useRef(false);

  // Auto-download only files that arrive after mount (never a backlog).
  useEffect(() => {
    for (const item of items) {
      if (item.kind !== 'file') continue;
      for (const file of itemFiles(item)) {
        if (file.clipboardKind === 'image') {
          if (clipboardCopySeenRef.current.has(file.transferId)) continue;
          clipboardCopySeenRef.current.add(file.transferId);
          if (initedRef.current) {
            copyImageOfferToClipboard(file).then((ok) => {
              if (ok) toast.success(t('transfer.toast.clipboardImageCopied'));
              else toast.warning(t('transfer.toast.clipboardImageCopyAutoFailed'));
            });
          }
          continue;
        }

        if (seenRef.current.has(file.transferId)) continue;
        seenRef.current.add(file.transferId);
        if (initedRef.current && autoDownload) {
          triggerDownload(file);
        }
      }
    }
    initedRef.current = true;
  }, [items, autoDownload, t]);

  const toggleAutoDownload = (value: boolean) => {
    setAutoDownload(value);
    try {
      localStorage.setItem(AUTO_DOWNLOAD_KEY, value ? '1' : '0');
    } catch {
      /* ignore */
    }
  };

  const handleCopy = async (text: string) => {
    const ok = await copyToClipboard(text);
    if (ok) toast.success(t('transfer.toast.copied'));
    else toast.error(t('transfer.toast.copyFailed'));
  };

  const handleCopyImage = async (file: ReturnType<typeof itemFiles>[number]) => {
    const ok = await copyImageOfferToClipboard(file);
    if (ok) toast.success(t('transfer.toast.clipboardImageCopied'));
    else toast.error(t('transfer.toast.clipboardImageCopyFailed'));
  };

  const handlePreview = (file: ReturnType<typeof itemFiles>[number]) =>
    openPhotoSwipeFromUrl(transferDownloadUrl(file.transferId));

  const formatTime = (ms: number) => new Date(ms).toLocaleTimeString();
  const formatFileSummary = (count: number, size: number) =>
    t(count === 1 ? 'transfer.inbox.singleFileSummary' : 'transfer.inbox.fileSummary', {
      count,
      size: formatBytes(size),
    });

  return (
    <Card className="border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl">
      <CardHeader className="pb-4">
        <div className="flex items-center justify-between gap-3">
          <CardTitle className="text-lg font-semibold tracking-tight flex items-center gap-2">
            <InboxIcon className="size-4 text-amber-500" />
            {t('transfer.inbox.title')}
            {items.length > 0 && <Badge variant="secondary" className="text-[10px]">{items.length}</Badge>}
          </CardTitle>
          {items.length > 0 && (
            <Button variant="ghost" size="sm" onClick={onClear} className="h-8 gap-1.5 text-xs text-muted-foreground">
              <Trash2 className="size-3.5" />
              {t('transfer.inbox.clear')}
            </Button>
          )}
        </div>
        <div className="flex items-center gap-2 mt-1">
          <Switch id="auto-download" checked={autoDownload} onCheckedChange={toggleAutoDownload} className="scale-90" />
          <Label htmlFor="auto-download" className="cursor-pointer text-xs text-muted-foreground">
            {t('transfer.inbox.autoDownload')}
          </Label>
        </div>
      </CardHeader>
      <CardContent>
        {items.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 py-10 text-center">
            <InboxIcon className="size-8 text-muted-foreground/60" />
            <p className="text-sm text-muted-foreground">{t('transfer.inbox.empty')}</p>
          </div>
        ) : (
          <ScrollArea className="max-h-[420px] pr-2">
            <div className="space-y-3">
              {items.map((item) => {
                const files = itemFiles(item);
                const totalSize = files.reduce((sum, file) => sum + file.size, 0);
                const isClipboardImage = files.length === 1 && files[0]?.clipboardKind === 'image';

                return (
                  <div key={item.id} className="rounded-lg border border-border/50 bg-background/40 p-3">
                    <div className="mb-2 flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-1.5 text-[11px] text-muted-foreground">
                        {item.kind === 'text' ? (
                          <MessageSquareText className="size-3.5 shrink-0" />
                        ) : (
                          <FileDown className="size-3.5 shrink-0" />
                        )}
                        <span className="truncate">{item.from?.name ?? t('transfer.inbox.unknownDevice')}</span>
                        <span className="shrink-0">· {formatTime(item.receivedAt)}</span>
                      </div>
                      <button
                        type="button"
                        onClick={() => onRemove(item.id)}
                        className="shrink-0 text-muted-foreground hover:text-foreground"
                        aria-label={t('transfer.inbox.remove')}
                      >
                        <X className="size-3.5" />
                      </button>
                    </div>

                    {item.kind === 'text' ? (
                      <div className="space-y-2">
                        <pre className="max-h-40 whitespace-pre-wrap break-words overflow-y-auto rounded-md bg-muted/50 px-3 py-2 font-sans text-sm">
                          {item.text}
                        </pre>
                        <div className="flex justify-end">
                          <Button variant="outline" size="sm" onClick={() => handleCopy(item.text ?? '')} className="h-8 gap-1.5 text-xs">
                            <Copy className="size-3.5" />
                            {t('transfer.inbox.copy')}
                          </Button>
                        </div>
                      </div>
                    ) : (
                      files.length > 0 && (
                        <div className="space-y-2">
                          <div className="text-[11px] font-medium text-muted-foreground">
                            {isClipboardImage ? t('transfer.inbox.clipboardImage') : formatFileSummary(files.length, totalSize)}
                          </div>
                          <div className="space-y-2">
                            {files.map((file) => {
                              const fileIsImage = isImageOffer(file);
                              return (
                                <div
                                  key={file.transferId}
                                  className="grid min-w-0 gap-2 rounded-xl border border-border/40 bg-zinc-50/30 px-3 py-2 text-xs dark:bg-zinc-900/10 sm:flex sm:items-center sm:gap-3"
                                >
                                  <div className="flex min-w-0 items-center gap-3 sm:flex-1">
                                    {fileIsImage ? (
                                      <button
                                        type="button"
                                        onClick={() => handlePreview(file)}
                                        title={t('common.preview')}
                                        aria-label={t('common.preview')}
                                        className="flex size-12 shrink-0 cursor-zoom-in items-center justify-center overflow-hidden rounded-lg border border-border/40 bg-background transition-opacity hover:opacity-80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                                      >
                                        <img
                                          src={transferDownloadUrl(file.transferId)}
                                          alt={file.name}
                                          className="h-full w-full object-cover"
                                        />
                                      </button>
                                    ) : (
                                      <div className="shrink-0 rounded-lg border border-border/40 bg-background p-1.5">
                                        <FileIcon className="size-4 text-violet-500" />
                                      </div>
                                    )}
                                    <div className="min-w-0 flex-1">
                                      <div className="truncate font-medium text-zinc-700 dark:text-zinc-300" title={file.name}>
                                        {file.name}
                                      </div>
                                      <div className="flex min-w-0 items-center gap-1.5 text-[10px] text-muted-foreground">
                                        {fileIsImage && <ImageIcon className="size-3 shrink-0" />}
                                        <span>{formatBytes(file.size)}</span>
                                      </div>
                                    </div>
                                  </div>
                                  <div className={fileIsImage ? 'grid min-w-0 grid-cols-2 gap-2 sm:flex sm:shrink-0' : 'flex min-w-0 sm:shrink-0'}>
                                    {fileIsImage && (
                                      <Button
                                        variant="outline"
                                        size="sm"
                                        onClick={() => handleCopyImage(file)}
                                        className="h-8 w-full min-w-0 gap-1.5 text-xs sm:w-auto"
                                      >
                                        <Copy className="size-3.5 shrink-0" />
                                        <span className="truncate">{t('transfer.inbox.copyImage')}</span>
                                      </Button>
                                    )}
                                    <Button
                                      variant="outline"
                                      size="sm"
                                      onClick={() => triggerDownload(file)}
                                      className="h-8 w-full min-w-0 gap-1.5 text-xs sm:w-auto"
                                    >
                                      <Download className="size-3.5 shrink-0" />
                                      <span className="truncate">{t('transfer.inbox.download')}</span>
                                    </Button>
                                  </div>
                                </div>
                              );
                            })}
                          </div>
                        </div>
                      )
                    )}
                  </div>
                );
              })}
            </div>
          </ScrollArea>
        )}
      </CardContent>
    </Card>
  );
}
