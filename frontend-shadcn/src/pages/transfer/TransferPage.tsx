import { PageHeader } from '@/components/common/PageHeader';
import { MediaPreviewProvider, type VideoPreviewState } from '@/components/edit/MediaPreview';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { useTransfer } from '@/hooks/use-transfer';
import { ArrowLeftRight } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ChatPanel } from './ChatPanel';
import { ConversationList } from './ConversationList';
import { PeerGrid } from './PeerGrid';

export default function TransferPage() {
  const { t } = useTranslation();
  usePageTitle(t('breadcrumb.transfer'));
  const transfer = useTransfer();
  const [qrOpen, setQrOpen] = useState(false);
  const [pendingFiles, setPendingFiles] = useState<File[]>([]);
  const [videoPreview, setVideoPreview] = useState<VideoPreviewState>(null);
  const serverIp = transfer.serverIps[0] ?? '';
  const panelOpen = transfer.activePeerDeviceId !== null;

  const unreadByDevice = useMemo(
    () => Object.fromEntries(transfer.conversations.map((conversation) => [conversation.peerDeviceId, conversation.unread])),
    [transfer.conversations],
  );

  const handleSelectPeer = (deviceId: string) => {
    setPendingFiles([]);
    transfer.openConversation(deviceId);
  };

  const handleDropFiles = (deviceId: string, files: File[]) => {
    setPendingFiles(files);
    transfer.openConversation(deviceId);
  };

  const handleOpenConversation = (deviceId: string) => {
    setPendingFiles([]);
    transfer.openConversation(deviceId);
  };

  const handlePanelOpenChange = (open: boolean) => {
    if (!open) {
      transfer.closeConversation();
      setPendingFiles([]);
    }
  };

  return (
    <MediaPreviewProvider videoPreview={videoPreview} onVideoPreviewChange={setVideoPreview}>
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
          activePeerDeviceId={transfer.activePeerDeviceId}
          unreadByDevice={unreadByDevice}
          deviceName={transfer.deviceName}
          serverIp={serverIp}
          qrOpen={qrOpen}
          onQrOpenChange={setQrOpen}
          onSelect={handleSelectPeer}
          onDropFiles={handleDropFiles}
        />

        <ConversationList
          conversations={transfer.conversations}
          totalUnread={transfer.totalUnread}
          autoDownload={transfer.autoDownload}
          onAutoDownloadChange={transfer.setAutoDownload}
          onOpen={handleOpenConversation}
          onRemove={transfer.clearConversation}
          onClearAll={transfer.clearAll}
        />

        <ChatPanel
          open={panelOpen}
          onOpenChange={handlePanelOpenChange}
          conversation={transfer.activeConversation}
          initialFiles={pendingFiles}
          onSendText={transfer.sendText}
          onSendFile={transfer.sendFile}
          uploadProgress={transfer.uploadProgress}
        />
      </div>
    </MediaPreviewProvider>
  );
}
