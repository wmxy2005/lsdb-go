import type { ApiResult, PCInfo } from '@/api/types';
import { apiRequest, getToken } from '@/api/client';
import { CONFIG } from '@/constants';

export type SyncItemParams = {
  base: string;
  category: string;
  item: string;
};

export type CommandTaskStartResult = {
  processId: string;
};

export type SyncTaskStartResult = CommandTaskStartResult;

export type CommandStartParams = {
  path?: string;
  base?: string;
  category?: string;
  item?: string;
};

export async function openFolder(path: string) {
  return apiRequest<ApiResult<string>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}opendir`, {
    method: 'POST',
    params: { path },
  });
}

export async function syncFolder(params: SyncItemParams) {
  return apiRequest<ApiResult<string>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}sync`, {
    method: 'POST',
    params,
  });
}

export async function startCommandTask(name: string, params: CommandStartParams = {}) {
  return apiRequest<ApiResult<CommandTaskStartResult>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}${name}/start`, {
    method: 'POST',
    params,
  });
}

export function getCommandTaskStreamUrl(name: string, processId: string) {
  const params = new URLSearchParams({ processId });
  const token = getToken();
  if (token) {
    params.set('token', token);
  }
  return `${CONFIG.apiUrl}${CONFIG.cmdUrl}${name}/stream?${params.toString()}`;
}

export async function cancelCommandTask(name: string, processId: string) {
  return apiRequest<ApiResult<boolean>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}${name}/cancel`, {
    method: 'POST',
    params: { processId },
  });
}

export async function startSyncTask(params: SyncItemParams) {
  return startCommandTask('sync', params);
}

export function getSyncTaskStreamUrl(processId: string) {
  return getCommandTaskStreamUrl('sync', processId);
}

export async function shutdown(restart: boolean) {
  return apiRequest<ApiResult<string>>(
    `${CONFIG.apiUrl}${CONFIG.cmdUrl}${restart ? 'restart' : 'shutdown'}`,
    { method: 'POST' },
  );
}

export type CmdExtraArg = {
  name: string;
  value: string;
};

export type CmdSchedule = {
  id: number;
  name: string;
  description: string;
  enabled: boolean;
  notifyEnabled: boolean;
  kind: 'once' | 'cron' | 'startup';
  intervalHours: number;
  runAt: string;
  cronExpr: string;
  path: string;
  base: string;
  category: string;
  item: string;
  extraArgs: CmdExtraArg[];
  onceDone: boolean;
  lastRunAt: string;
  lastStatus: string;
  lastMessage: string;
  lastStartedAt: string;
  running: boolean;
  processId: string;
  createdAt: string;
  updatedAt: string;
};

export type CmdScheduleInput = {
  name: string;
  description?: string;
  enabled?: boolean;
  notifyEnabled?: boolean;
  kind: 'once' | 'cron' | 'startup';
  intervalHours?: number;
  runAt?: string;
  cronExpr?: string;
  path?: string;
  base?: string;
  category?: string;
  item?: string;
  extraArgs?: CmdExtraArg[];
};

export async function listCmdSchedules() {
  return apiRequest<ApiResult<CmdSchedule[]>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}schedules`, {
    method: 'GET',
  });
}

export async function createCmdSchedule(input: CmdScheduleInput) {
  return apiRequest<ApiResult<CmdSchedule>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}schedules`, {
    method: 'POST',
    data: input,
  });
}

export async function updateCmdSchedule(id: number, input: CmdScheduleInput) {
  return apiRequest<ApiResult<CmdSchedule>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}schedules/${id}`, {
    method: 'PUT',
    data: input,
  });
}

export async function deleteCmdSchedule(id: number) {
  return apiRequest<ApiResult<boolean>>(`${CONFIG.apiUrl}${CONFIG.cmdUrl}schedules/${id}`, {
    method: 'DELETE',
  });
}

export type CmdScheduleRunStartResult = {
  processId: string;
  name: string;
};

export type CmdScheduleResult = {
  processId: string;
  name: string;
  status: 'running' | 'ok' | 'error';
  startedAt: string;
  finishedAt: string;
  output: string;
  message: string;
};

export async function getCmdScheduleResult(id: number, completedOnly = false) {
  return apiRequest<ApiResult<CmdScheduleResult | null>>(
    `${CONFIG.apiUrl}${CONFIG.cmdUrl}schedules/${id}/result`, {
      method: 'GET', params: completedOnly ? { completed: true } : undefined,
    },
  );
}

export async function runCmdScheduleNow(id: number) {
  return apiRequest<ApiResult<CmdScheduleRunStartResult>>(
    `${CONFIG.apiUrl}${CONFIG.cmdUrl}schedules/${id}/run`,
    { method: 'POST' },
  );
}

export async function getPcStats() {
  return apiRequest<ApiResult<PCInfo>>(`${CONFIG.apiUrl}/api/pc`, { method: 'GET' });
}

export function getPcStatsStreamUrl() {
  const baseUrl = `${CONFIG.apiUrl}/api/pc/stream`;
  const token = getToken();
  if (!token) return baseUrl;
  return `${baseUrl}?token=${encodeURIComponent(token)}`;
}

export function speedTestUrl(type: 'ping' | 'download' | 'upload', bytes?: number) {
  const params = new URLSearchParams();
  if (bytes) params.set('bytes', String(bytes));
  if (type === 'download') params.set('_', String(Date.now()));
  const query = params.toString();
  return `${CONFIG.apiUrl}/api/speedtest/${type}${query ? `?${query}` : ''}`;
}
