import { apiRequest, authHeaders, getToken } from '@/api/client';
import type { ApiResult } from '@/api/types';
import { CONFIG } from '@/constants';

export type TransferPeer = {
  id: string;
  deviceId: string;
  name: string;
  username: string;
  kind?: string;
};

export type TransferFileOffer = {
  transferId: string;
  name: string;
  size: number;
  mime?: string;
  batchId?: string;
  batchTotal?: number;
  batchIndex?: number;
  clipboardKind?: 'image';
};

export type UploadBatchMeta = {
  batchId: string;
  batchTotal: number;
  batchIndex: number;
};

export type UploadFileOptions = {
  batch?: UploadBatchMeta;
  clipboardKind?: 'image';
};

// EventSource can't set an Authorization header, so the JWT rides in the query
// string (mirrors getPcStatsStreamUrl in api/cmd.ts).
export function getTransferStreamUrl(deviceId: string, name: string, kind: string): string {
  const params = new URLSearchParams({ deviceId, name, kind });
  const token = getToken();
  if (token) params.set('token', token);
  return `${CONFIG.apiUrl}/api/transfer/stream?${params.toString()}`;
}

// Anchor downloads can't set headers either, so the token rides in the query.
export function transferDownloadUrl(transferId: string): string {
  const token = getToken();
  const query = token ? `?token=${encodeURIComponent(token)}` : '';
  return `${CONFIG.apiUrl}/api/transfer/file/${encodeURIComponent(transferId)}${query}`;
}

export async function sendText(from: string, to: string, text: string) {
  return apiRequest<ApiResult<null>>(`${CONFIG.apiUrl}/api/transfer/text`, {
    method: 'POST',
    data: { from, to, text },
  });
}

export async function renameDevice(id: string, name: string) {
  return apiRequest<ApiResult<null>>(`${CONFIG.apiUrl}/api/transfer/rename`, {
    method: 'POST',
    data: { id, name },
  });
}

// Uses XMLHttpRequest rather than fetch because fetch cannot report upload
// progress. Mirrors the raw-fetch upload in api/resource.ts otherwise.
export function uploadFile(
  from: string,
  to: string,
  file: File,
  onProgress?: (pct: number) => void,
  options?: UploadFileOptions,
): Promise<ApiResult<{ transferId: string }>> {
  return new Promise((resolve, reject) => {
    const params = new URLSearchParams({ from, to });
    if (options?.batch) {
      params.set('batchId', options.batch.batchId);
      params.set('batchTotal', String(options.batch.batchTotal));
      params.set('batchIndex', String(options.batch.batchIndex));
    }
    if (options?.clipboardKind) {
      params.set('clipboardKind', options.clipboardKind);
    }
    const xhr = new XMLHttpRequest();
    xhr.open('POST', `${CONFIG.apiUrl}/api/transfer/file?${params.toString()}`);
    xhr.withCredentials = true;
    for (const [key, value] of Object.entries(authHeaders())) {
      xhr.setRequestHeader(key, value);
    }
    xhr.upload.onprogress = (event) => {
      if (onProgress && event.lengthComputable) {
        onProgress((event.loaded / event.total) * 100);
      }
    };
    xhr.onload = () => {
      try {
        resolve(JSON.parse(xhr.responseText) as ApiResult<{ transferId: string }>);
      } catch {
        if (xhr.status >= 200 && xhr.status < 300) resolve({ success: true });
        else reject(new Error(`HTTP ${xhr.status}`));
      }
    };
    xhr.onerror = () => reject(new Error('network error'));
    const formData = new FormData();
    formData.append('file', file);
    xhr.send(formData);
  });
}
