import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import type { TransferConversation, TransferMessage } from '@/hooks/use-transfer';
import { cn } from '@/lib/utils';
import { Copy, MessagesSquare, Trash2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { FileOfferCards } from './FileOfferCards';
import { copyToClipboard, deviceKindIcon } from './helpers';

type ConversationListProps = {
  conversations: TransferConversation[];
  totalUnread: number;
  autoDownload: boolean;
  onAutoDownloadChange: (value: boolean) => void;
  onOpen: (deviceId: string) => void;
  onRemove: (deviceId: string) => void;
  onClearAll: () => void;
};

function messageFiles(message: TransferMessage) {
  return message.files ?? (message.file ? [message.file] : []);
}

export function ConversationList({
  conversations,
  totalUnread,
  autoDownload,
  onAutoDownloadChange,
  onOpen,
  onRemove,
  onClearAll,
}: ConversationListProps) {
  const { t } = useTranslation();

  const formatTime = (ms: number) => new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

  const handleCopy = async (text: string) => {
    const ok = await copyToClipboard(text);
    if (ok) toast.success(t('transfer.toast.copied'));
    else toast.error(t('transfer.toast.copyFailed'));
  };

  return (
    <Card className="border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl">
      <CardHeader className="pb-4">
        <div className="flex items-center justify-between gap-3">
          <CardTitle className="text-lg font-semibold tracking-tight flex items-center gap-2">
            <MessagesSquare className="size-4 text-amber-500" />
            {t('transfer.messages.title')}
            {totalUnread > 0 && <Badge className="text-[10px]">{totalUnread}</Badge>}
          </CardTitle>
          {conversations.length > 0 && (
            <Button variant="ghost" size="sm" onClick={onClearAll} className="h-8 gap-1.5 text-xs text-muted-foreground">
              <Trash2 className="size-3.5" />
              {t('transfer.messages.clearAll')}
            </Button>
          )}
        </div>
        <div className="flex items-center gap-2 mt-1">
          <Switch id="auto-download" checked={autoDownload} onCheckedChange={onAutoDownloadChange} className="scale-90" />
          <Label htmlFor="auto-download" className="cursor-pointer text-xs text-muted-foreground">
            {t('transfer.inbox.autoDownload')}
          </Label>
        </div>
      </CardHeader>
      <CardContent>
        {conversations.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 py-10 text-center">
            <MessagesSquare className="size-8 text-muted-foreground/60" />
            <p className="text-sm text-muted-foreground">{t('transfer.messages.empty')}</p>
          </div>
        ) : (
          <div className="max-h-[520px] min-w-0 overflow-x-hidden overflow-y-auto pr-1">
            <div className="min-w-0 space-y-2">
              {conversations.map((conversation) => {
                const Icon = deviceKindIcon(conversation.peer?.kind);
                const last = conversation.lastMessage;
                const name = conversation.peer?.name ?? t('transfer.inbox.unknownDevice');
                const isOut = last.direction === 'out';
                const files = messageFiles(last);
                return (
                  <div
                    key={conversation.peerDeviceId}
                    className={cn(
                      'min-w-0 overflow-hidden rounded-lg border transition-colors',
                      conversation.unread > 0 ? 'border-primary/40 bg-primary/5' : 'border-border/50 bg-background/40',
                    )}
                  >
                    {/* Header — opens the chat panel */}
                    <div className="flex items-center gap-3 p-3">
                      <button
                        type="button"
                        onClick={() => onOpen(conversation.peerDeviceId)}
                        className="flex min-w-0 flex-1 items-center gap-3 text-left"
                        title={t('transfer.messages.openChat')}
                      >
                        <span className="relative shrink-0">
                          <span
                            className={cn(
                              'flex size-9 items-center justify-center rounded-lg border',
                              conversation.online ? 'border-border/40 bg-background' : 'border-border/30 bg-muted/40',
                            )}
                          >
                            <Icon className={cn('size-4', conversation.online ? 'text-zinc-600 dark:text-zinc-300' : 'text-muted-foreground')} />
                          </span>
                          {conversation.online && (
                            <span className="absolute -bottom-0.5 -right-0.5 size-2.5 rounded-full border-2 border-card bg-emerald-500" />
                          )}
                        </span>
                        <div className="flex min-w-0 flex-1 items-center gap-2">
                          <span className={cn('truncate text-sm font-medium', !conversation.online && 'text-muted-foreground')}>{name}</span>
                          {conversation.unread > 0 && (
                            <Badge className="h-4 shrink-0 px-1.5 text-[10px]">{conversation.unread}</Badge>
                          )}
                          <span className="ml-auto shrink-0 text-[10px] text-muted-foreground">{formatTime(last.at)}</span>
                        </div>
                      </button>
                      <button
                        type="button"
                        onClick={() => onRemove(conversation.peerDeviceId)}
                        className="shrink-0 text-muted-foreground transition-colors hover:text-foreground"
                        aria-label={t('transfer.inbox.remove')}
                        title={t('transfer.inbox.remove')}
                      >
                        <X className="size-3.5" />
                      </button>
                    </div>

                    {/* Last message — full content with actions */}
                    <div className="px-3 pb-3">
                      {last.kind === 'text' ? (
                        <div className="flex min-w-0 items-start gap-2 rounded-lg bg-muted/40 px-3 py-2">
                          <pre className="m-0 max-h-48 min-w-0 flex-1 overflow-x-hidden overflow-y-auto whitespace-pre-wrap break-words [overflow-wrap:anywhere] font-sans text-sm">
                            {isOut && <span className="text-muted-foreground">{t('transfer.chat.you')}: </span>}
                            {last.text}
                          </pre>
                          <button
                            type="button"
                            onClick={() => handleCopy(last.text ?? '')}
                            className="shrink-0 rounded-md p-1 text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
                            title={t('transfer.inbox.copy')}
                            aria-label={t('transfer.inbox.copy')}
                          >
                            <Copy className="size-3.5" />
                          </button>
                        </div>
                      ) : (
                        <div className="space-y-1">
                          {isOut && <div className="px-1 text-[10px] text-muted-foreground">{t('transfer.chat.you')}</div>}
                          <FileOfferCards files={files} />
                        </div>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
