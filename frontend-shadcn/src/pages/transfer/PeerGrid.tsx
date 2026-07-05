import type { TransferPeer } from '@/api/transfer';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { cn } from '@/lib/utils';
import { Loader2, Users } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { deviceKindIcon, type DeviceKind } from './helpers';
import { QrCode } from './QrCode';

type PeerGridProps = {
  peers: TransferPeer[];
  deviceId: string;
  deviceKind: DeviceKind;
  connected: boolean;
  target: string | null;
  deviceName: string;
  serverIp?: string;
  qrOpen: boolean;
  onQrOpenChange: (open: boolean) => void;
  onSelect: (id: string) => void;
  onDropFiles: (id: string, files: File[]) => void;
};

export function PeerGrid({
  peers,
  deviceId,
  deviceKind,
  connected,
  target,
  deviceName,
  serverIp,
  qrOpen,
  onQrOpenChange,
  onSelect,
  onDropFiles,
}: PeerGridProps) {
  const { t } = useTranslation();
  const others = useMemo(() => {
    const byDevice = new Map<string, TransferPeer>();
    for (const peer of peers) {
      if (peer.deviceId === deviceId) continue;
      byDevice.set(peer.deviceId || peer.id, peer);
    }
    return Array.from(byDevice.values());
  }, [deviceId, peers]);
  const SelfIcon = deviceKindIcon(deviceKind);
  const transferUrl = useMemo(() => transferLanUrl(serverIp), [serverIp]);

  const [dragId, setDragId] = useState<string | null>(null);

  const tileBase =
    'flex flex-col items-center justify-center gap-2 rounded-xl border p-4 text-center transition-all duration-150 min-h-[112px] lg:min-h-[88px] lg:gap-1.5 lg:p-3';

  return (
    <Card className="border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl">
      <CardHeader className="pb-4">
        <CardTitle className="text-lg font-semibold tracking-tight flex items-center gap-2">
          <Users className="size-4 text-indigo-500" />
          {t('transfer.peers.title')}
          <span
            className="relative flex h-2 w-2"
            title={connected ? t('transfer.peers.online') : t('transfer.toast.disconnected')}
          >
            {connected && (
              <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
            )}
            <span className={cn('relative inline-flex rounded-full h-2 w-2', connected ? 'bg-emerald-500' : 'bg-zinc-400')} />
          </span>
        </CardTitle>
      </CardHeader>
      <CardContent>
        {!connected ? (
          <div className="flex flex-col items-center justify-center gap-2 py-10 text-center">
            <Loader2 className="size-6 text-amber-500 animate-spin" />
            <p className="text-sm text-muted-foreground">{t('transfer.peers.connecting')}</p>
          </div>
        ) : (
          <>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
              {serverIp && transferUrl && (
                <button
                  type="button"
                  onClick={() => onQrOpenChange(true)}
                  className={cn(tileBase, 'hidden cursor-pointer border-border/50 bg-background/40 hover:border-primary/40 hover:bg-accent/50 lg:flex lg:flex-row')}
                  title={transferUrl}
                >
                  <QrCode value={transferUrl} title={transferUrl} className="size-24 rounded-md bg-white p-1 text-black lg:size-20" />
                  <div className="min-w-0 max-w-full lg:text-left">
                    <div className="text-[11px] font-medium uppercase text-muted-foreground">LAN IP</div>
                    <div className="max-w-full truncate font-mono text-sm">{serverIp}</div>
                  </div>
                </button>
              )}

              {/* This device */}
              <div className={cn(tileBase, 'border-sky-400/40 bg-sky-500/10')}>
                <SelfIcon className="size-7 text-sky-600 dark:text-sky-300 lg:size-6" />
                <span className="max-w-full truncate text-sm font-medium lg:text-xs">{deviceName}</span>
                <Badge
                  variant="outline"
                  className="border-sky-400/40 bg-sky-500/10 text-[10px] text-sky-700 dark:text-sky-200 lg:h-5 lg:px-1.5"
                >
                  {t('transfer.peers.thisDevice')}
                </Badge>
              </div>

              {/* Other devices */}
              {others.map((peer) => {
                const Icon = deviceKindIcon(peer.kind);
                const isSelected = peer.id === target;
                const isDragOver = dragId === peer.id;
                const subtitle = [peer.username, `#${peer.deviceId.slice(-4)}`].filter(Boolean).join(' · ');
                return (
                  <button
                    key={peer.id}
                    type="button"
                    onClick={() => onSelect(peer.id)}
                    onDragOver={(event) => {
                      event.preventDefault();
                      setDragId(peer.id);
                    }}
                    onDragLeave={() => setDragId((current) => (current === peer.id ? null : current))}
                    onDrop={(event) => {
                      event.preventDefault();
                      setDragId(null);
                      const dropped = Array.from(event.dataTransfer.files ?? []);
                      if (dropped.length > 0) onDropFiles(peer.id, dropped);
                    }}
                    className={cn(
                      tileBase,
                      'cursor-pointer',
                      isDragOver
                        ? 'border-primary bg-primary/10 ring-2 ring-primary/40'
                        : isSelected
                          ? 'border-primary bg-primary/10 ring-1 ring-primary/30'
                          : 'border-border/50 bg-background/40 hover:border-primary/40 hover:bg-accent/50',
                    )}
                  >
                    <Icon className={cn('size-7 lg:size-6', isSelected || isDragOver ? 'text-primary' : 'text-zinc-500 dark:text-zinc-400')} />
                    <span className="max-w-full truncate text-sm font-medium lg:text-xs">{peer.name}</span>
                    <span className="max-w-full truncate text-[10px] text-muted-foreground">{subtitle}</span>
                  </button>
                );
              })}
            </div>

            {others.length === 0 && (
              <p className="mt-4 text-center text-sm text-muted-foreground">{t('transfer.peers.empty')}</p>
            )}

            {serverIp && transferUrl && (
              <Dialog open={qrOpen} onOpenChange={onQrOpenChange}>
                <DialogContent
                  className="w-[calc(100vw-2rem)] max-w-sm"
                  onOpenAutoFocus={(event) => event.preventDefault()}
                  onCloseAutoFocus={(event) => event.preventDefault()}
                >
                  <DialogTitle className="sr-only">{transferUrl}</DialogTitle>
                  <div className="flex min-w-0 flex-col items-center gap-4 pt-2 text-center">
                    <QrCode
                      value={transferUrl}
                      title={transferUrl}
                      className="size-72 max-h-[calc(100vw-4rem)] max-w-[calc(100vw-4rem)] rounded-lg bg-white p-2 text-black"
                    />
                    <div className="min-w-0 max-w-full space-y-1">
                      <div className="font-mono text-sm font-medium">{serverIp}</div>
                      <div className="max-w-full truncate font-mono text-xs text-muted-foreground" title={transferUrl}>
                        {transferUrl}
                      </div>
                    </div>
                  </div>
                </DialogContent>
              </Dialog>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}

function transferLanUrl(serverIp?: string): string {
  if (!serverIp || typeof window === 'undefined') return '';
  const url = new URL(window.location.href);
  url.hostname = serverIp;
  url.pathname = '/transfer';
  url.search = '';
  url.hash = '';
  return url.toString();
}
