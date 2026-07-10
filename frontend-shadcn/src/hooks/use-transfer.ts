import {
  getTransferStreamUrl,
  renameDevice,
  sendText,
  uploadFile,
  type TransferFileOffer,
  type TransferPeer,
  type UploadFileOptions,
} from '@/api/transfer';
import { detectDeviceKind, detectDeviceName, type DeviceKind } from '@/pages/transfer/helpers';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

const DEVICE_ID_KEY = 'lsdb-transfer-device-id';
const DEVICE_NAME_KEY = 'lsdb-transfer-device-name';

export type TransferInboxItem = {
  id: string;
  kind: 'text' | 'file';
  from?: TransferPeer;
  text?: string;
  file?: TransferFileOffer;
  files?: TransferFileOffer[];
  batchId?: string;
  receivedAt: number;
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

let inboxSeq = 0;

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

function parseEvent(event: Event): TransferEventData | null {
  const data = (event as MessageEvent).data;
  if (typeof data !== 'string') return null;
  try {
    return JSON.parse(data) as TransferEventData;
  } catch {
    return null;
  }
}

function sameSender(a?: TransferPeer, b?: TransferPeer): boolean {
  return (a?.id ?? '') === (b?.id ?? '');
}

export function useTransfer() {
  const { t } = useTranslation();
  const [deviceId] = useState(getOrCreateDeviceId);
  const [deviceName, setDeviceNameState] = useState(getStoredDeviceName);
  const [deviceKind] = useState<DeviceKind>(detectDeviceKind);
  const [selfId, setSelfId] = useState<string | null>(null);
  const [serverIps, setServerIps] = useState<string[]>([]);
  const [peers, setPeers] = useState<TransferPeer[]>([]);
  const [inbox, setInbox] = useState<TransferInboxItem[]>([]);
  const [connected, setConnected] = useState(false);
  const [target, setTarget] = useState<string | null>(null);
  const [uploadProgress, setUploadProgress] = useState<number | null>(null);

  const nameRef = useRef(deviceName);
  nameRef.current = deviceName;
  const tRef = useRef(t);
  tRef.current = t;
  const selfIdRef = useRef<string | null>(null);
  const receivedFileToastRef = useRef<Set<string>>(new Set());

  const pushInbox = useCallback((item: Omit<TransferInboxItem, 'id' | 'receivedAt'>) => {
    inboxSeq += 1;
    setInbox((prev) => [{ ...item, id: `in-${inboxSeq}`, receivedAt: Date.now() }, ...prev].slice(0, 100));
  }, []);

  const pushFileInbox = useCallback((from: TransferPeer | undefined, file: TransferFileOffer) => {
    inboxSeq += 1;
    setInbox((prev) => {
      if (file.batchId) {
        const existingIndex = prev.findIndex(
          (item) => item.kind === 'file' && item.batchId === file.batchId && sameSender(item.from, from),
        );
        if (existingIndex >= 0) {
          const next = [...prev];
          const item = next[existingIndex];
          const files = item.files ?? (item.file ? [item.file] : []);
          if (files.some((currentFile) => currentFile.transferId === file.transferId)) return prev;
          next[existingIndex] = { ...item, files: [...files, file] };
          return next;
        }
      }

      const nextItem: TransferInboxItem = {
        id: `in-${inboxSeq}`,
        kind: 'file',
        from,
        file,
        files: [file],
        batchId: file.batchId,
        receivedAt: Date.now(),
      };
      return [nextItem, ...prev].slice(0, 100);
    });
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
        pushInbox({ kind: 'text', from: data.from, text: data.text });
        const name = data.from?.name ?? tRef.current('transfer.inbox.unknownDevice');
        toast.success(tRef.current('transfer.toast.receivedText', { name }));
      });
      es.addEventListener('file-offer', (event) => {
        const data = parseEvent(event);
        if (!active || !data?.file) return;
        pushFileInbox(data.from, data.file);
        const toastKey = data.file.batchId ? `${data.from?.id ?? 'unknown'}:${data.file.batchId}` : '';
        if (!toastKey || !receivedFileToastRef.current.has(toastKey)) {
          if (toastKey) receivedFileToastRef.current.add(toastKey);
          const name = data.from?.name ?? tRef.current('transfer.inbox.unknownDevice');
          toast.success(
            data.file.clipboardKind === 'image'
              ? tRef.current('transfer.toast.receivedClipboardImage', { name })
              : tRef.current('transfer.toast.receivedFile', { name, file: data.file.name }),
          );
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
  }, [deviceId, deviceKind, pushFileInbox, pushInbox]);

  // Drop the selected target if that device goes offline.
  useEffect(() => {
    if (target && !peers.some((peer) => peer.id === target)) {
      setTarget(null);
    }
  }, [peers, target]);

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

  const sendTextTo = useCallback(
    async (text: string) => {
      if (!selfIdRef.current || !target) return false;
      try {
        const res = await sendText(selfIdRef.current, target, text);
        if (res?.success) {
          toast.success(t('transfer.toast.textSent'));
          return true;
        }
        toast.error(res?.message ?? t('transfer.toast.sendFailed'));
      } catch {
        toast.error(t('transfer.toast.sendFailed'));
      }
      return false;
    },
    [target, t],
  );

  const sendFileTo = useCallback(
    async (file: File, options?: UploadFileOptions) => {
      if (!selfIdRef.current || !target) return false;
      setUploadProgress(0);
      try {
        const res = await uploadFile(selfIdRef.current, target, file, setUploadProgress, options);
        if (res?.success) {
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
    [target, t],
  );

  const clearInbox = useCallback(() => setInbox([]), []);
  const removeInboxItem = useCallback(
    (id: string) => setInbox((prev) => prev.filter((item) => item.id !== id)),
    [],
  );

  return {
    deviceId,
    deviceName,
    deviceKind,
    setDeviceName,
    selfId,
    serverIps,
    peers,
    inbox,
    connected,
    target,
    setTarget,
    sendText: sendTextTo,
    sendFile: sendFileTo,
    uploadProgress,
    clearInbox,
    removeInboxItem,
  };
}
