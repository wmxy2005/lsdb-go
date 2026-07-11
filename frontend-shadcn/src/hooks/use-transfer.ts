import {
  getTransferStreamUrl,
  renameDevice,
  sendText,
  uploadFile,
  type TransferFileOffer,
  type TransferPeer,
  type UploadFileOptions,
} from '@/api/transfer';
import {
  copyImageOfferToClipboard,
  detectDeviceKind,
  detectDeviceName,
  triggerDownload,
  type DeviceKind,
} from '@/pages/transfer/helpers';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

const DEVICE_ID_KEY = 'lsdb-transfer-device-id';
const DEVICE_NAME_KEY = 'lsdb-transfer-device-name';
const AUTO_DOWNLOAD_KEY = 'lsdb-transfer-auto-download';
const MAX_MESSAGES = 500;
const UNKNOWN_DEVICE = 'unknown';

export type TransferMessageStatus = 'sending' | 'sent' | 'failed';

/** One entry in a device conversation — sent (`out`) or received (`in`). */
export type TransferMessage = {
  id: string;
  peerDeviceId: string; // stable id of the OTHER device — the conversation key
  direction: 'in' | 'out';
  kind: 'text' | 'file';
  peer?: TransferPeer; // best-known info about the other device at message time
  text?: string;
  file?: TransferFileOffer;
  files?: TransferFileOffer[]; // batch-grouped files
  batchId?: string;
  status?: TransferMessageStatus; // outgoing only
  at: number;
};

/** A device thread, summarised for the conversation list. */
export type TransferConversation = {
  peerDeviceId: string;
  peer: TransferPeer | null; // live peer if online, else last-known from messages
  online: boolean;
  lastMessage: TransferMessage;
  unread: number;
};

/** The open panel's thread: live peer, online flag, and its messages. */
export type ActiveConversation = {
  peerDeviceId: string;
  peer: TransferPeer | null;
  online: boolean;
  messages: TransferMessage[];
};

type TransferEventData = {
  type?: string;
  selfId?: string;
  serverIps?: string[];
  peers?: TransferPeer[];
  from?: TransferPeer;
  text?: string;
  file?: TransferFileOffer;
};

let messageSeq = 0;

function nextMessageId(): string {
  messageSeq += 1;
  return `msg-${messageSeq}`;
}

function getOrCreateDeviceId(): string {
  try {
    const existing = localStorage.getItem(DEVICE_ID_KEY);
    if (existing) return existing;
    const id = crypto.randomUUID?.() ?? `dev-${Math.random().toString(36).slice(2)}${Date.now().toString(36)}`;
    localStorage.setItem(DEVICE_ID_KEY, id);
    return id;
  } catch {
    return `dev-${Date.now().toString(36)}`;
  }
}

function getStoredDeviceName(): string {
  try {
    const stored = localStorage.getItem(DEVICE_NAME_KEY);
    if (stored?.trim()) return stored;
  } catch {
    /* ignore */
  }
  return detectDeviceName();
}

function getStoredAutoDownload(): boolean {
  try {
    return localStorage.getItem(AUTO_DOWNLOAD_KEY) === '1';
  } catch {
    return false;
  }
}

function parseEvent(event: Event): TransferEventData | null {
  const data = (event as MessageEvent).data;
  if (typeof data !== 'string') return null;
  try {
    return JSON.parse(data) as TransferEventData;
  } catch {
    return null;
  }
}

export function useTransfer() {
  const { t } = useTranslation();
  const [deviceId] = useState(getOrCreateDeviceId);
  const [deviceName, setDeviceNameState] = useState(getStoredDeviceName);
  const [deviceKind] = useState<DeviceKind>(detectDeviceKind);
  const [selfId, setSelfId] = useState<string | null>(null);
  const [serverIps, setServerIps] = useState<string[]>([]);
  const [peers, setPeers] = useState<TransferPeer[]>([]);
  const [messages, setMessages] = useState<TransferMessage[]>([]);
  const [unreadByDevice, setUnreadByDevice] = useState<Record<string, number>>({});
  const [connected, setConnected] = useState(false);
  const [activePeerDeviceId, setActivePeerDeviceId] = useState<string | null>(null);
  const [uploadProgress, setUploadProgress] = useState<number | null>(null);
  const [autoDownload, setAutoDownloadState] = useState(getStoredAutoDownload);

  const nameRef = useRef(deviceName);
  nameRef.current = deviceName;
  const tRef = useRef(t);
  tRef.current = t;
  const selfIdRef = useRef<string | null>(null);
  const peersRef = useRef(peers);
  peersRef.current = peers;
  const activeDeviceIdRef = useRef(activePeerDeviceId);
  activeDeviceIdRef.current = activePeerDeviceId;
  const autoDownloadRef = useRef(autoDownload);
  autoDownloadRef.current = autoDownload;
  const receivedFileToastRef = useRef<Set<string>>(new Set());
  const autoSeenRef = useRef<Set<string>>(new Set());

  // Bump the unread counter for a conversation unless it is the one on screen.
  const bumpUnread = useCallback((did: string) => {
    if (activeDeviceIdRef.current === did) return;
    setUnreadByDevice((prev) => ({ ...prev, [did]: (prev[did] ?? 0) + 1 }));
  }, []);

  const appendTextMessage = useCallback(
    (
      direction: 'in' | 'out',
      peerDeviceId: string,
      peer: TransferPeer | undefined,
      text: string,
      status?: TransferMessageStatus,
    ): string => {
      const id = nextMessageId();
      setMessages((prev) =>
        [...prev, { id, peerDeviceId, direction, kind: 'text', peer, text, status, at: Date.now() } as TransferMessage].slice(
          -MAX_MESSAGES,
        ),
      );
      return id;
    },
    [],
  );

  // Append a file, folding it into an existing batch message when one matches.
  const appendFileMessage = useCallback(
    (direction: 'in' | 'out', peerDeviceId: string, peer: TransferPeer | undefined, file: TransferFileOffer) => {
      setMessages((prev) => {
        if (file.batchId) {
          const index = prev.findIndex(
            (message) =>
              message.kind === 'file' &&
              message.direction === direction &&
              message.batchId === file.batchId &&
              message.peerDeviceId === peerDeviceId,
          );
          if (index >= 0) {
            const existing = prev[index];
            const files = existing.files ?? (existing.file ? [existing.file] : []);
            if (files.some((current) => current.transferId === file.transferId)) return prev;
            const next = [...prev];
            next[index] = { ...existing, files: [...files, file] };
            return next;
          }
        }
        const message: TransferMessage = {
          id: nextMessageId(),
          peerDeviceId,
          direction,
          kind: 'file',
          peer,
          file,
          files: [file],
          batchId: file.batchId,
          at: Date.now(),
        };
        return [...prev, message].slice(-MAX_MESSAGES);
      });
    },
    [],
  );

  const updateMessageStatus = useCallback((id: string, status: TransferMessageStatus) => {
    setMessages((prev) => prev.map((message) => (message.id === id ? { ...message, status } : message)));
  }, []);

  // Open the SSE receive channel once; reconnect with backoff on error. The
  // current device name is read from a ref so a rename never re-runs the effect.
  useEffect(() => {
    let active = true;
    let source: EventSource | null = null;
    let reconnectTimer: number | undefined;
    let attempts = 0;

    const connect = () => {
      if (!active) return;
      const es = new EventSource(getTransferStreamUrl(deviceId, nameRef.current, deviceKind), { withCredentials: true });
      source = es;

      es.addEventListener('welcome', (event) => {
        const data = parseEvent(event);
        if (!active || !data?.selfId) return;
        attempts = 0;
        selfIdRef.current = data.selfId;
        setSelfId(data.selfId);
        setServerIps(data.serverIps ?? []);
        setConnected(true);
      });
      es.addEventListener('peers', (event) => {
        const data = parseEvent(event);
        if (!active || !data) return;
        setPeers(data.peers ?? []);
      });
      es.addEventListener('text', (event) => {
        const data = parseEvent(event);
        if (!active || !data?.text) return;
        const did = data.from?.deviceId ?? UNKNOWN_DEVICE;
        appendTextMessage('in', did, data.from, data.text);
        bumpUnread(did);
        if (activeDeviceIdRef.current !== did) {
          const name = data.from?.name ?? tRef.current('transfer.inbox.unknownDevice');
          toast.success(tRef.current('transfer.toast.receivedText', { name }));
        }
      });
      es.addEventListener('file-offer', (event) => {
        const data = parseEvent(event);
        if (!active || !data?.file) return;
        const file = data.file;
        const did = data.from?.deviceId ?? UNKNOWN_DEVICE;
        appendFileMessage('in', did, data.from, file);
        bumpUnread(did);

        // Auto clipboard-image copy / auto-download, once per transfer id. These
        // fire here (not in a component) so they work with the panel closed.
        if (!autoSeenRef.current.has(file.transferId)) {
          autoSeenRef.current.add(file.transferId);
          if (file.clipboardKind === 'image') {
            copyImageOfferToClipboard(file).then((ok) => {
              if (ok) toast.success(tRef.current('transfer.toast.clipboardImageCopied'));
              else toast.warning(tRef.current('transfer.toast.clipboardImageCopyAutoFailed'));
            });
          } else if (autoDownloadRef.current) {
            triggerDownload(file);
          }
        }

        // One toast per batch, and only when the thread isn't already on screen.
        const toastKey = file.batchId ? `${did}:${file.batchId}` : '';
        if (!toastKey || !receivedFileToastRef.current.has(toastKey)) {
          if (toastKey) receivedFileToastRef.current.add(toastKey);
          if (activeDeviceIdRef.current !== did) {
            const name = data.from?.name ?? tRef.current('transfer.inbox.unknownDevice');
            toast.success(
              file.clipboardKind === 'image'
                ? tRef.current('transfer.toast.receivedClipboardImage', { name })
                : tRef.current('transfer.toast.receivedFile', { name, file: file.name }),
            );
          }
        }
      });
      es.onerror = () => {
        if (!active) return;
        es.close();
        setConnected(false);
        setSelfId(null);
        selfIdRef.current = null;
        const delay = Math.min(5000, 1000 * 2 ** attempts);
        attempts += 1;
        reconnectTimer = window.setTimeout(connect, delay);
      };
    };

    connect();

    return () => {
      active = false;
      if (reconnectTimer) window.clearTimeout(reconnectTimer);
      source?.close();
    };
  }, [deviceId, deviceKind, appendFileMessage, appendTextMessage, bumpUnread]);

  const setDeviceName = useCallback(
    (name: string) => {
      const trimmed = name.trim();
      if (!trimmed || trimmed === nameRef.current) return;
      setDeviceNameState(trimmed);
      try {
        localStorage.setItem(DEVICE_NAME_KEY, trimmed);
      } catch {
        /* ignore */
      }
      if (selfIdRef.current) {
        renameDevice(selfIdRef.current, trimmed)
          .then((res) => {
            if (res?.success) toast.success(t('transfer.toast.deviceRenamed'));
          })
          .catch(() => {});
      }
    },
    [t],
  );

  // Resolve the live connection id for the active conversation's device.
  const resolveActiveTarget = useCallback((): { deviceId: string; peer: TransferPeer } | null => {
    const did = activeDeviceIdRef.current;
    if (!did || !selfIdRef.current) return null;
    const peer = peersRef.current.find((candidate) => candidate.deviceId === did);
    if (!peer) return null;
    return { deviceId: did, peer };
  }, []);

  const sendTextTo = useCallback(
    async (text: string) => {
      const resolved = resolveActiveTarget();
      if (!resolved) {
        toast.error(t('transfer.toast.deviceOffline'));
        return false;
      }
      const messageId = appendTextMessage('out', resolved.deviceId, resolved.peer, text, 'sending');
      try {
        const res = await sendText(selfIdRef.current!, resolved.peer.id, text);
        if (res?.success) {
          updateMessageStatus(messageId, 'sent');
          return true;
        }
        updateMessageStatus(messageId, 'failed');
        toast.error(res?.message ?? t('transfer.toast.sendFailed'));
      } catch {
        updateMessageStatus(messageId, 'failed');
        toast.error(t('transfer.toast.sendFailed'));
      }
      return false;
    },
    [t, appendTextMessage, updateMessageStatus, resolveActiveTarget],
  );

  const sendFileTo = useCallback(
    async (file: File, options?: UploadFileOptions) => {
      const resolved = resolveActiveTarget();
      if (!resolved) {
        toast.error(t('transfer.toast.deviceOffline'));
        return false;
      }
      setUploadProgress(0);
      try {
        const res = await uploadFile(selfIdRef.current!, resolved.peer.id, file, setUploadProgress, options);
        if (res?.success) {
          const transferId = res.data?.transferId;
          if (transferId) {
            appendFileMessage('out', resolved.deviceId, resolved.peer, {
              transferId,
              name: file.name,
              size: file.size,
              mime: file.type || undefined,
              batchId: options?.batch?.batchId,
              batchTotal: options?.batch?.batchTotal,
              batchIndex: options?.batch?.batchIndex,
              clipboardKind: options?.clipboardKind,
            });
          }
          if (!options?.batch) {
            toast.success(
              options?.clipboardKind === 'image'
                ? t('transfer.toast.clipboardImageSent')
                : t('transfer.toast.fileSent'),
            );
          }
          return true;
        }
        if (!options?.batch) toast.error(res?.message ?? t('transfer.toast.sendFailed'));
      } catch {
        if (!options?.batch) toast.error(t('transfer.toast.sendFailed'));
      } finally {
        setUploadProgress(null);
      }
      return false;
    },
    [t, appendFileMessage, resolveActiveTarget],
  );

  const openConversation = useCallback((did: string) => {
    setActivePeerDeviceId(did);
    setUnreadByDevice((prev) => {
      if (!prev[did]) return prev;
      const next = { ...prev };
      delete next[did];
      return next;
    });
  }, []);

  const closeConversation = useCallback(() => setActivePeerDeviceId(null), []);

  const clearConversation = useCallback((did: string) => {
    setMessages((prev) => prev.filter((message) => message.peerDeviceId !== did));
    setUnreadByDevice((prev) => {
      if (!prev[did]) return prev;
      const next = { ...prev };
      delete next[did];
      return next;
    });
  }, []);

  const clearAll = useCallback(() => {
    setMessages([]);
    setUnreadByDevice({});
  }, []);

  const setAutoDownload = useCallback((value: boolean) => {
    setAutoDownloadState(value);
    try {
      localStorage.setItem(AUTO_DOWNLOAD_KEY, value ? '1' : '0');
    } catch {
      /* ignore */
    }
  }, []);

  const conversations = useMemo<TransferConversation[]>(() => {
    const byDevice = new Map<string, TransferMessage[]>();
    for (const message of messages) {
      const list = byDevice.get(message.peerDeviceId);
      if (list) list.push(message);
      else byDevice.set(message.peerDeviceId, [message]);
    }
    const out: TransferConversation[] = [];
    for (const [did, list] of byDevice) {
      const livePeer = peers.find((peer) => peer.deviceId === did) ?? null;
      const lastMessage = list[list.length - 1];
      out.push({
        peerDeviceId: did,
        peer: livePeer ?? lastMessage.peer ?? null,
        online: !!livePeer,
        lastMessage,
        unread: unreadByDevice[did] ?? 0,
      });
    }
    out.sort((a, b) => b.lastMessage.at - a.lastMessage.at);
    return out;
  }, [messages, peers, unreadByDevice]);

  const activeConversation = useMemo<ActiveConversation | null>(() => {
    if (!activePeerDeviceId) return null;
    const livePeer = peers.find((peer) => peer.deviceId === activePeerDeviceId) ?? null;
    const list = messages.filter((message) => message.peerDeviceId === activePeerDeviceId);
    return {
      peerDeviceId: activePeerDeviceId,
      peer: livePeer ?? list[list.length - 1]?.peer ?? null,
      online: !!livePeer,
      messages: list,
    };
  }, [activePeerDeviceId, peers, messages]);

  const totalUnread = useMemo(
    () => Object.values(unreadByDevice).reduce((sum, count) => sum + count, 0),
    [unreadByDevice],
  );

  return {
    deviceId,
    deviceName,
    deviceKind,
    setDeviceName,
    selfId,
    serverIps,
    peers,
    connected,
    conversations,
    totalUnread,
    activePeerDeviceId,
    activeConversation,
    openConversation,
    closeConversation,
    clearConversation,
    clearAll,
    sendText: sendTextTo,
    sendFile: sendFileTo,
    uploadProgress,
    autoDownload,
    setAutoDownload,
  };
}
