import type { TransferPeer, UploadFileOptions } from '@/api/transfer';
import { Button } from '@/components/ui/button';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Progress } from '@/components/ui/progress';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import { openPhotoSwipeFromUrl } from '@/lib/photoswipe';
import { ClipboardPaste, File as FileIcon, ImagePlus, Loader2, Send, Trash2, Upload, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { canReadClipboard, deviceKindIcon, formatBytes, isImageFile, readClipboard, readClipboardImage } from './helpers';

type SendDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  targetPeer: TransferPeer | null;
  initialFiles: File[];
  onSendText: (text: string) => Promise<boolean>;
  onSendFile: (file: File, options?: UploadFileOptions) => Promise<boolean>;
  uploadProgress: number | null;
};

type SelectedFile = {
  id: string;
  file: File;
};

function createUploadBatchId(): string {
  return crypto.randomUUID?.() ?? `batch-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

/** Live image thumbnail for a locally selected file; clicking opens the lightbox. */
function FileThumb({ file, label }: { file: File; label: string }) {
  const [url, setUrl] = useState('');
  useEffect(() => {
    const objectUrl = URL.createObjectURL(file);
    setUrl(objectUrl);
    return () => URL.revokeObjectURL(objectUrl);
  }, [file]);
  return (
    <button
      type="button"
      onClick={() => url && openPhotoSwipeFromUrl(url)}
      title={label}
      aria-label={label}
      className="flex size-9 shrink-0 cursor-zoom-in items-center justify-center overflow-hidden rounded-lg border border-border/40 bg-background transition-opacity hover:opacity-80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
    >
      {url && <img src={url} alt={file.name} className="h-full w-full object-cover" />}
    </button>
  );
}

export function SendDialog({
  open,
  onOpenChange,
  targetPeer,
  initialFiles,
  onSendText,
  onSendFile,
  uploadProgress,
}: SendDialogProps) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<'text' | 'file' | 'image'>('text');
  const [text, setText] = useState('');
  const [files, setFiles] = useState<SelectedFile[]>([]);
  const [clipboardImage, setClipboardImage] = useState<SelectedFile | null>(null);
  const [imagePreviewUrl, setImagePreviewUrl] = useState('');
  const [sending, setSending] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [currentUploadId, setCurrentUploadId] = useState<string | null>(null);
  const [currentUploadPosition, setCurrentUploadPosition] = useState<{ current: number; total: number } | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const fileSeqRef = useRef(0);

  const uploading = uploadProgress !== null;
  const disabled = !targetPeer || sending;
  const TargetIcon = deviceKindIcon(targetPeer?.kind);
  const targetName = targetPeer?.name ?? '';
  const dialogTitlePrefix = t('transfer.send.dialogTitle', { name: '' }).trim();
  const totalFileSize = files.reduce((sum, item) => sum + item.file.size, 0);
  const fileSummary = t('transfer.send.fileSummary', {
    count: files.length,
    size: formatBytes(totalFileSize),
  });

  const toSelectedFiles = (nextFiles: File[]) =>
    nextFiles.map((nextFile) => {
      fileSeqRef.current += 1;
      return { id: `${Date.now()}-${fileSeqRef.current}`, file: nextFile };
    });

  const toSelectedFile = (file: File) => {
    fileSeqRef.current += 1;
    return { id: `${Date.now()}-${fileSeqRef.current}`, file };
  };

  useEffect(() => {
    if (!open) return;
    setSending(false);
    setDragging(false);
    setCurrentUploadId(null);
    setCurrentUploadPosition(null);
    setClipboardImage(null);
    if (initialFiles.length > 0) {
      setMode('file');
      setFiles(toSelectedFiles(initialFiles));
    } else {
      setMode('text');
      setFiles([]);
      setText('');
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  }, [initialFiles, open]);

  useEffect(() => {
    if (!clipboardImage) {
      setImagePreviewUrl('');
      return;
    }
    const url = URL.createObjectURL(clipboardImage.file);
    setImagePreviewUrl(url);
    return () => URL.revokeObjectURL(url);
  }, [clipboardImage]);

  const handlePaste = async () => {
    const clip = await readClipboard();
    if (clip) setText((prev) => (prev ? `${prev}\n${clip}` : clip));
    else toast.error(t('transfer.send.clipboardUnavailable'));
  };

  const handleSendText = async () => {
    if (!text.trim() || disabled) return;
    setSending(true);
    const ok = await onSendText(text);
    setSending(false);
    if (ok) {
      setText('');
      onOpenChange(false);
    }
  };

  const handleSendFile = async () => {
    if (files.length === 0 || disabled) return;
    setSending(true);
    const pending = [...files];
    const failed: SelectedFile[] = [];
    const batchId = pending.length > 1 ? createUploadBatchId() : null;

    for (let index = 0; index < pending.length; index += 1) {
      const item = pending[index];
      setCurrentUploadId(item.id);
      setCurrentUploadPosition({ current: index + 1, total: pending.length });
      const batch = batchId
        ? { batchId, batchTotal: pending.length, batchIndex: index + 1 }
        : undefined;
      const ok = await onSendFile(item.file, batch ? { batch } : undefined);
      if (ok) {
        setFiles((current) => current.filter((currentItem) => currentItem.id !== item.id));
      } else {
        failed.push(item);
      }
    }

    setCurrentUploadId(null);
    setCurrentUploadPosition(null);
    setSending(false);
    if (failed.length === 0) {
      if (batchId) toast.success(t('transfer.toast.fileSent'));
      setFiles([]);
      if (fileInputRef.current) fileInputRef.current.value = '';
      onOpenChange(false);
    } else {
      if (batchId) toast.error(t('transfer.toast.sendFailed'));
      setFiles(failed);
    }
  };

  const handleReadClipboardImage = async () => {
    if (sending) return;
    const result = await readClipboardImage();
    if (result.ok) {
      setClipboardImage(toSelectedFile(result.file));
      setMode('image');
      return;
    }
    const messageKey =
      result.reason === 'empty'
        ? 'transfer.send.clipboardImageEmpty'
        : result.reason === 'unsupported'
          ? 'transfer.send.clipboardImageUnsupported'
          : 'transfer.send.clipboardImageDenied';
    toast.error(t(messageKey));
  };

  const handleSendClipboardImage = async () => {
    if (!clipboardImage || disabled) return;
    setSending(true);
    setCurrentUploadId(clipboardImage.id);
    const ok = await onSendFile(clipboardImage.file, { clipboardKind: 'image' });
    setCurrentUploadId(null);
    setSending(false);
    if (ok) {
      setClipboardImage(null);
      onOpenChange(false);
    }
  };

  const onDrop = (event: React.DragEvent) => {
    event.preventDefault();
    setDragging(false);
    const dropped = Array.from(event.dataTransfer.files ?? []);
    if (dropped.length > 0) setFiles((current) => [...current, ...toSelectedFiles(dropped)]);
  };

  const modeButton = (value: 'text' | 'file' | 'image', label: string) => (
    <button
      type="button"
      onClick={() => setMode(value)}
      className={cn(
        'min-w-0 flex-1 rounded-md px-3 py-1.5 text-xs font-semibold transition-colors',
        mode === value ? 'bg-background shadow-sm text-foreground' : 'text-muted-foreground hover:text-foreground',
      )}
    >
      <span className="block truncate">{label}</span>
    </button>
  );

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="right"
        showCloseButton={false}
        className="flex h-full w-full flex-col gap-0 overflow-hidden border-l border-border/40 bg-background/95 p-0 backdrop-blur-md sm:max-w-2xl"
      >
        <div className="absolute right-4 top-4 z-20 flex items-center gap-0.5 rounded-md border border-border/50 bg-background/80 p-0.5 shadow-sm shadow-black/5 backdrop-blur-md dark:bg-zinc-950/70">
          <button
            type="button"
            aria-label="Close"
            title="Close"
            onClick={() => onOpenChange(false)}
            className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
          >
            <X className="size-3.5" />
          </button>
        </div>
        <SheetHeader className="relative min-w-0 shrink-0 space-y-1 border-b border-border/40 bg-zinc-50/50 px-6 py-5 pr-16 text-left dark:bg-zinc-900/10">
          <div className="flex w-full min-w-0 items-center gap-3">
            <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
              <TargetIcon className="size-5" />
            </span>
            <div className="min-w-0 flex-1 overflow-hidden">
              <SheetTitle className="flex min-w-0 max-w-full items-baseline gap-1 overflow-hidden text-lg font-semibold leading-none tracking-tight text-zinc-900 dark:text-zinc-50">
                <span className="shrink-0">{dialogTitlePrefix}</span>
                <span className="min-w-0 truncate">{targetName}</span>
              </SheetTitle>
              <SheetDescription className="mt-1 block max-w-full truncate text-xs text-muted-foreground">
                {[targetPeer?.username, targetPeer?.deviceId ? `#${targetPeer.deviceId.slice(-4)}` : '']
                  .filter(Boolean)
                  .join(' · ')}
              </SheetDescription>
            </div>
          </div>
        </SheetHeader>

        <div className="min-h-0 min-w-0 flex-1 space-y-4 overflow-y-auto px-6 py-6">
          <div className="flex min-w-0 gap-1 rounded-lg bg-muted/60 p-1">
            {modeButton('text', t('transfer.send.textTab'))}
            {modeButton('file', t('transfer.send.fileTab'))}
            {modeButton('image', t('transfer.send.imageTab'))}
          </div>

          {mode === 'text' ? (
            <div className="min-w-0">
              <Textarea
                value={text}
                onChange={(event) => setText(event.target.value)}
                placeholder={t('transfer.send.textPlaceholder')}
                rows={5}
                className="min-h-[35svh] min-w-0 resize-none overflow-y-auto text-sm [field-sizing:fixed] sm:min-h-16"
              />
            </div>
          ) : mode === 'file' ? (
            <div
              className={cn(
                'min-w-0 space-y-5 rounded-xl border border-dashed border-transparent p-1 transition-colors',
                dragging && 'border-primary/50 bg-primary/5',
              )}
              onDragEnter={(event) => {
                event.preventDefault();
                if (event.dataTransfer.types.includes('Files')) setDragging(true);
              }}
              onDragOver={(event) => {
                event.preventDefault();
                event.dataTransfer.dropEffect = 'copy';
                setDragging(true);
              }}
              onDragLeave={() => setDragging(false)}
              onDrop={onDrop}
            >
              <input
                ref={fileInputRef}
                type="file"
                multiple
                className="hidden"
                onChange={(event) => {
                  const selected = Array.from(event.target.files ?? []);
                  if (selected.length > 0) setFiles((current) => [...current, ...toSelectedFiles(selected)]);
                  event.target.value = '';
                }}
              />
              {files.length > 0 ? (
                <div className="max-h-[280px] space-y-2 overflow-y-auto pr-1">
                  {files.map((item) => (
                    <div
                      key={item.id}
                      className="flex items-center justify-between gap-3 rounded-xl border border-border/40 bg-zinc-50/30 px-4 py-2.5 text-xs transition-all duration-200 hover:bg-zinc-50 dark:bg-zinc-900/10 dark:hover:bg-zinc-900/20"
                    >
                      <div className="flex min-w-0 flex-1 items-center gap-2.5">
                        {isImageFile(item.file) ? (
                          <FileThumb file={item.file} label={t('common.preview')} />
                        ) : (
                          <div className="shrink-0 rounded-lg border border-border/40 bg-background p-1.5">
                            <FileIcon className="size-4 text-violet-500" />
                          </div>
                        )}
                        <div className="min-w-0 flex-1">
                          <div className="truncate font-mono font-medium text-zinc-700 dark:text-zinc-300" title={item.file.name}>
                            {item.file.name}
                          </div>
                          <div className="text-[10px] text-muted-foreground">{formatBytes(item.file.size)}</div>
                        </div>
                        {sending && currentUploadId === item.id && currentUploadPosition && (
                          <span className="shrink-0 text-[10px] font-semibold text-primary">
                            {t('transfer.send.uploadIndex', currentUploadPosition)}
                          </span>
                        )}
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        disabled={sending}
                        className="size-8 shrink-0 rounded-lg text-zinc-400 transition-colors hover:bg-destructive/10 hover:text-destructive"
                        onClick={() => setFiles((current) => current.filter((currentItem) => currentItem.id !== item.id))}
                        title={t('transfer.send.clearFile')}
                        aria-label={t('transfer.send.clearFile')}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  ))}
                </div>
              ) : (
                <button
                  type="button"
                  onClick={() => fileInputRef.current?.click()}
                  className={cn(
                    'flex min-h-[35svh] w-full min-w-0 flex-col items-center justify-center gap-2 rounded-xl border border-dashed px-4 py-8 text-center transition-colors sm:min-h-0',
                    dragging ? 'border-primary bg-primary/5' : 'border-border/60 hover:bg-accent/40',
                  )}
                  disabled={sending}
                >
                  <Upload className="size-6 text-muted-foreground" />
                  <span className="max-w-full truncate text-sm font-medium">{t('transfer.send.pickFile')}</span>
                  <span className="max-w-full truncate text-[11px] text-muted-foreground">{t('transfer.send.dropHint')}</span>
                </button>
              )}
              <div className="space-y-2 border-t border-border/30 pt-4">
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => fileInputRef.current?.click()}
                    disabled={sending}
                    className="h-9 rounded-lg border-border/60 px-4 text-xs font-semibold transition-colors hover:bg-zinc-100 dark:hover:bg-zinc-800/60"
                  >
                    <Upload className="size-3.5" />
                    {t('transfer.send.pickFiles')}
                  </Button>
                  <span className="text-[10px] text-muted-foreground">
                    {files.length > 0 ? fileSummary : t('transfer.send.multiFileHint')}
                  </span>
                </div>
              </div>
            </div>
          ) : (
            <div className="min-w-0 space-y-4">
              {clipboardImage ? (
                <div className="space-y-3">
                  <div className="overflow-hidden rounded-xl border border-border/40 bg-zinc-50/30 dark:bg-zinc-900/10">
                    <div className="flex min-h-[220px] items-center justify-center bg-muted/40 p-3">
                      {imagePreviewUrl && (
                        <img
                          src={imagePreviewUrl}
                          alt={clipboardImage.file.name}
                          className="max-h-[45svh] max-w-full rounded-lg object-contain"
                        />
                      )}
                    </div>
                    <div className="flex min-w-0 items-center justify-between gap-3 border-t border-border/40 px-4 py-3 text-xs">
                      <div className="min-w-0">
                        <div className="truncate font-medium text-zinc-700 dark:text-zinc-300" title={clipboardImage.file.name}>
                          {clipboardImage.file.name}
                        </div>
                        <div className="text-[10px] text-muted-foreground">{formatBytes(clipboardImage.file.size)}</div>
                      </div>
                      <div className="flex shrink-0 items-center gap-2">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={sending}
                          onClick={handleReadClipboardImage}
                          className="h-8 gap-1.5 text-xs"
                        >
                          <ImagePlus className="size-3.5" />
                          {t('transfer.send.replaceClipboardImage')}
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          disabled={sending}
                          className="size-8 rounded-lg text-zinc-400 transition-colors hover:bg-destructive/10 hover:text-destructive"
                          onClick={() => setClipboardImage(null)}
                          title={t('transfer.send.clearClipboardImage')}
                          aria-label={t('transfer.send.clearClipboardImage')}
                        >
                          <Trash2 className="size-3.5" />
                        </Button>
                      </div>
                    </div>
                  </div>
                </div>
              ) : (
                <button
                  type="button"
                  onClick={handleReadClipboardImage}
                  className="flex min-h-[35svh] w-full min-w-0 flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-border/60 px-4 py-8 text-center transition-colors hover:bg-accent/40 sm:min-h-[220px]"
                  disabled={sending}
                >
                  <ImagePlus className="size-6 text-muted-foreground" />
                  <span className="max-w-full truncate text-sm font-medium">{t('transfer.send.readClipboardImage')}</span>
                  <span className="max-w-full truncate text-[11px] text-muted-foreground">{t('transfer.send.clipboardImageHint')}</span>
                </button>
              )}
            </div>
          )}
        </div>

        <div className="shrink-0 border-t border-border/40 bg-zinc-50/60 px-6 py-4 pb-[calc(1rem+env(safe-area-inset-bottom))] dark:bg-zinc-950/20">
          {mode === 'text' ? (
            <div className="grid min-w-0 gap-2 sm:flex sm:items-center sm:justify-between">
              {canReadClipboard() ? (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={handlePaste}
                  className="h-9 w-full min-w-0 gap-2 rounded-lg border-border/60 text-xs font-semibold transition-colors hover:bg-zinc-100 dark:hover:bg-zinc-800/60 sm:w-auto"
                >
                  <ClipboardPaste className="size-3.5" />
                  <span className="truncate">{t('transfer.send.readClipboard')}</span>
                </Button>
              ) : (
                <span className="min-w-0 text-[11px] text-muted-foreground sm:flex-1">{t('transfer.send.pasteHint')}</span>
              )}
              <Button
                onClick={handleSendText}
                disabled={disabled || !text.trim()}
                className="h-9 w-full min-w-0 gap-2 rounded-lg text-xs font-semibold shadow-sm shadow-primary/10 transition-all duration-200 sm:w-auto"
              >
                {sending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
                <span className="truncate">{t('transfer.send.send')}</span>
              </Button>
            </div>
          ) : mode === 'file' ? (
            <div className="min-w-0 space-y-3">
              {uploading && (
                <div className="space-y-1.5">
                  <div className="flex items-center justify-between gap-3 text-[10px] font-medium text-muted-foreground">
                    <span>{currentUploadPosition ? t('transfer.send.uploadIndex', currentUploadPosition) : fileSummary}</span>
                    <span>{Math.round(uploadProgress ?? 0)}%</span>
                  </div>
                  <Progress value={uploadProgress ?? 0} className="h-2" />
                </div>
              )}
              <div className="flex min-w-0 justify-end">
                <Button
                  onClick={handleSendFile}
                  disabled={disabled || files.length === 0}
                  className="h-9 w-full min-w-0 gap-2 rounded-lg text-xs font-semibold shadow-sm shadow-primary/10 transition-all duration-200 sm:w-auto"
                >
                  {sending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
                  <span className="truncate">
                    {uploading
                      ? t('transfer.send.uploading', { pct: Math.round(uploadProgress ?? 0) })
                      : t('transfer.send.send')}
                  </span>
                </Button>
              </div>
            </div>
          ) : (
            <div className="min-w-0 space-y-3">
              {uploading && (
                <div className="space-y-1.5">
                  <div className="flex items-center justify-between gap-3 text-[10px] font-medium text-muted-foreground">
                    <span>{clipboardImage?.file.name ?? t('transfer.send.imageTab')}</span>
                    <span>{Math.round(uploadProgress ?? 0)}%</span>
                  </div>
                  <Progress value={uploadProgress ?? 0} className="h-2" />
                </div>
              )}
              <div className="flex min-w-0 justify-end">
                <Button
                  onClick={handleSendClipboardImage}
                  disabled={disabled || !clipboardImage}
                  className="h-9 w-full min-w-0 gap-2 rounded-lg text-xs font-semibold shadow-sm shadow-primary/10 transition-all duration-200 sm:w-auto"
                >
                  {sending ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
                  <span className="truncate">
                    {uploading
                      ? t('transfer.send.uploading', { pct: Math.round(uploadProgress ?? 0) })
                      : t('transfer.send.send')}
                  </span>
                </Button>
              </div>
            </div>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}
