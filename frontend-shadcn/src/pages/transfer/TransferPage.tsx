import { PageHeader } from '@/components/common/PageHeader';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { useTransfer } from '@/hooks/use-transfer';
import { ArrowLeftRight } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Inbox } from './Inbox';
import { PeerGrid } from './PeerGrid';
import { SendDialog } from './SendDialog';

export default function TransferPage() {
  const { t } = useTranslation();
  usePageTitle(t('breadcrumb.transfer'));
  const transfer = useTransfer();
  const [dialogOpen, setDialogOpen] = useState(false);
  const [qrOpen, setQrOpen] = useState(false);
  const [pendingFiles, setPendingFiles] = useState<File[]>([]);
  const targetPeer = transfer.peers.find((peer) => peer.id === transfer.target) ?? null;
  const serverIp = transfer.serverIps[0] ?? '';

  useEffect(() => {
    if (dialogOpen && !targetPeer) {
      setDialogOpen(false);
      setPendingFiles([]);
    }
  }, [dialogOpen, targetPeer]);

  const handleSelectPeer = (id: string) => {
    transfer.setTarget(id);
    setPendingFiles([]);
    setDialogOpen(true);
  };

  const handleDropFiles = (id: string, files: File[]) => {
    transfer.setTarget(id);
    setPendingFiles(files);
    setDialogOpen(true);
  };

  const handleDialogOpenChange = (open: boolean) => {
    setDialogOpen(open);
    if (!open) setPendingFiles([]);
  };

  return (
    <div className="space-y-6 animate-fade-in-up">
      <PageHeader
        title={t('transfer.pageTitle')}
        description={t('transfer.pageDescription')}
        icon={
          <button
            type="button"
            onClick={() => setQrOpen(true)}
            disabled={!serverIp}
            className="inline-flex size-7 items-center justify-center rounded-md text-primary transition-colors hover:bg-accent disabled:pointer-events-none disabled:opacity-60"
            aria-label={t('transfer.pageTitle')}
          >
            <ArrowLeftRight className="size-6" />
          </button>
        }
      />

      <PeerGrid
        peers={transfer.peers}
        deviceId={transfer.deviceId}
        deviceKind={transfer.deviceKind}
        connected={transfer.connected}
        target={transfer.target}
        deviceName={transfer.deviceName}
        serverIp={serverIp}
        qrOpen={qrOpen}
        onQrOpenChange={setQrOpen}
        onSelect={handleSelectPeer}
        onDropFiles={handleDropFiles}
      />

      <Inbox items={transfer.inbox} onClear={transfer.clearInbox} onRemove={transfer.removeInboxItem} />

      <SendDialog
        open={dialogOpen}
        onOpenChange={handleDialogOpenChange}
        targetPeer={targetPeer}
        initialFiles={pendingFiles}
        onSendText={transfer.sendText}
        onSendFile={transfer.sendFile}
        uploadProgress={transfer.uploadProgress}
      />
    </div>
  );
}
