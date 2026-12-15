import type { TransferFileOffer } from '@/api/transfer';
import type { TransferMessage } from '@/hooks/use-transfer';
import { cn } from '@/lib/utils';
import { AlertCircle, Copy, Loader2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { FileOfferCards } from './FileOfferCards';
import { copyToClipboard } from './helpers';

type MessageBubbleProps = {
  message: TransferMessage;
};

function messageFiles(message: TransferMessage): TransferFileOffer[] {
  return message.files ?? (message.file ? [message.file] : []);
}

export function MessageBubble({ message }: MessageBubbleProps) {
  const { t } = useTranslation();
  const isOut = message.direction === 'out';
  const time = new Date(message.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

  const handleCopy = async (text: string) => {
    const ok = await copyToClipboard(text);
    if (ok) toast.success(t('transfer.toast.copied'));
    else toast.error(t('transfer.toast.copyFailed'));
  };

  const files = messageFiles(message);

  return (
    <div className={cn('flex w-full min-w-0', isOut ? 'justify-end' : 'justify-start')}>
      <div className={cn('group flex max-w-[85%] min-w-0 flex-col gap-1', isOut ? 'items-end' : 'items-start')}>
        {message.kind === 'text' ? (
          <div
            className={cn(
              'max-w-full min-w-0 rounded-2xl px-3.5 py-2 text-sm shadow-sm',
              isOut ? 'rounded-br-md bg-primary text-primary-foreground' : 'rounded-bl-md bg-muted text-foreground',
              message.status === 'sending' && 'opacity-70',
            )}
          >
            <pre className="m-0 max-w-full whitespace-pre-wrap break-words [overflow-wrap:anywhere] font-sans">{message.text}</pre>
          </div>
        ) : (
          <div
            className={cn(
              'max-w-full min-w-0 rounded-2xl border p-2.5 shadow-sm',
              isOut ? 'rounded-br-md border-primary/30 bg-primary/5' : 'rounded-bl-md border-border/60 bg-muted/40',
              message.status === 'sending' && 'opacity-70',
            )}
          >
            <FileOfferCards files={files} />
          </div>
        )}

        <div className={cn('flex items-center gap-2 px-1 text-[10px] text-muted-foreground', isOut ? 'flex-row-reverse' : '')}>
          <span>{time}</span>
          {message.kind === 'text' && (
            <button
              type="button"
              onClick={() => handleCopy(message.text ?? '')}
              className="inline-flex items-center gap-0.5 text-muted-foreground opacity-0 transition hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100"
              title={t('transfer.inbox.copy')}
              aria-label={t('transfer.inbox.copy')}
            >
              <Copy className="size-2.5" />
              {t('transfer.inbox.copy')}
            </button>
          )}
          {isOut && message.status === 'sending' && <Loader2 className="size-2.5 animate-spin" />}
          {isOut && message.status === 'failed' && (
            <span className="flex items-center gap-0.5 text-destructive">
              <AlertCircle className="size-2.5" />
              {t('transfer.chat.failed')}
            </span>
          )}
        </div>
      </div>
    </div>
  );
}
