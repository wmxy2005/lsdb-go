import { transferDownloadUrl, type TransferFileOffer } from '@/api/transfer';
import { Button } from '@/components/ui/button';
import { useMediaPreview } from '@/components/edit/MediaPreview';
import { Copy, Download, File as FileIcon, Film, Image as ImageIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { copyImageOfferToClipboard, formatBytes, isImageOffer, isVideoOffer, triggerDownload } from './helpers';

type FileOfferCardsProps = {
  files: TransferFileOffer[];
};

function previewKindOf(file: TransferFileOffer): 'image' | 'video' | null {
  if (isImageOffer(file)) return 'image';
  if (isVideoOffer(file)) return 'video';
  return null;
}

/** Renders one or more received/sent files with preview, copy-image and download actions. */
export function FileOfferCards({ files }: FileOfferCardsProps) {
  const { t } = useTranslation();
  const { openMediaPreview } = useMediaPreview();
  if (files.length === 0) return null;

  const totalSize = files.reduce((sum, file) => sum + file.size, 0);
  const isClipboardImage = files.length === 1 && files[0]?.clipboardKind === 'image';
  const summary = isClipboardImage
    ? t('transfer.inbox.clipboardImage')
    : t(files.length === 1 ? 'transfer.inbox.singleFileSummary' : 'transfer.inbox.fileSummary', {
        count: files.length,
        size: formatBytes(totalSize),
      });

  const handleCopyImage = async (file: TransferFileOffer) => {
    const ok = await copyImageOfferToClipboard(file);
    if (ok) toast.success(t('transfer.toast.clipboardImageCopied'));
    else toast.error(t('transfer.toast.clipboardImageCopyFailed'));
  };

  const handlePreview = (file: TransferFileOffer, kind: 'image' | 'video') =>
    openMediaPreview({ url: transferDownloadUrl(file.transferId), filename: file.name, kind });

  return (
    <div className="space-y-2">
      <div className="px-1 text-[11px] font-medium text-muted-foreground">{summary}</div>
      <div className="space-y-2">
        {files.map((file) => {
          const previewKind = previewKindOf(file);
          return (
            <div
              key={file.transferId}
              className="grid min-w-0 gap-2 rounded-xl border border-border/40 bg-background/70 px-3 py-2 text-xs sm:flex sm:items-center sm:gap-3"
            >
              <div className="flex min-w-0 items-center gap-3 sm:flex-1">
                {previewKind === 'image' ? (
                  <button
                    type="button"
                    onClick={() => handlePreview(file, 'image')}
                    title={t('common.preview')}
                    aria-label={t('common.preview')}
                    className="flex size-12 shrink-0 cursor-zoom-in items-center justify-center overflow-hidden rounded-lg border border-border/40 bg-background transition-opacity hover:opacity-80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                  >
                    <img src={transferDownloadUrl(file.transferId)} alt={file.name} className="h-full w-full object-cover" />
                  </button>
                ) : previewKind === 'video' ? (
                  <button
                    type="button"
                    onClick={() => handlePreview(file, 'video')}
                    title={t('common.preview')}
                    aria-label={t('common.preview')}
                    className="flex size-12 shrink-0 cursor-zoom-in items-center justify-center rounded-lg border border-border/40 bg-background transition-colors hover:bg-zinc-100 dark:hover:bg-zinc-800/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                  >
                    <Film className="size-5 text-violet-500" />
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
                    {previewKind === 'image' && <ImageIcon className="size-3 shrink-0" />}
                    {previewKind === 'video' && <Film className="size-3 shrink-0" />}
                    <span>{formatBytes(file.size)}</span>
                  </div>
                </div>
              </div>
              <div className={previewKind === 'image' ? 'grid min-w-0 grid-cols-2 gap-2 sm:flex sm:shrink-0' : 'flex min-w-0 sm:shrink-0'}>
                {previewKind === 'image' && (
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
  );
}
