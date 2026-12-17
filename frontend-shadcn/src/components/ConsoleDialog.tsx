import {
  cancelCommandTask,
  getCommandTaskStreamUrl,
  startCommandTask,
  type CmdExtraArg,
  type SyncItemParams,
} from '@/api/cmd';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { ScrollArea } from '@/components/ui/scroll-area';
import { cn } from '@/lib/utils';
import { getHistoryMessageToAppend, getHistoryOutput } from '@/lib/console-history';
import { listenToTaskStream, type TaskStreamPayload } from '@/lib/task-stream';
import { CheckCircle2, LoaderCircle, Maximize2, Minimize2, ServerCrash, Square, TerminalSquare, X } from 'lucide-react';
import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

type LogLine = { time: string; text: string; type?: 'success' | 'error' };
type ConsoleStatus = 'idle' | 'running' | 'success' | 'error';

export type ConsoleParams = {
  path?: string;
  base?: string;
  category?: string;
  item?: string;
  extraArgs?: CmdExtraArg[];
};

export type CommandTaskRef = ConsoleParams & {
  name: string;
  processId: string;
  label?: string;
  scheduleId?: number;
  syncTarget?: SyncItemParams;
};

export type ConsoleHistory = ConsoleParams & {
  name: string;
  status: 'ok' | 'error';
  message: string;
  output?: string;
  lastRunAt?: string;
  syncTarget?: SyncItemParams;
};

const GENERIC_DONE_MESSAGE = 'Command complete';

function appendOutputLines(
  prev: LogLine[],
  time: string,
  text: string | undefined,
  type?: 'success' | 'error',
) {
  const normalized = (text ?? '').replace(/\r\n/g, '\n').replace(/\r/g, '\n');
  const parts = normalized
    .split('\n')
    .map((part) => part.trimEnd())
    .filter((part) => part.length > 0);

  if (parts.length === 0) {
    return prev;
  }

  return [...prev, ...parts.map((part) => ({ time, text: part, type }))];
}

function hasScriptLogLines(lines: LogLine[], bootstrapText: string) {
  return lines.some((line) => !line.type && line.text !== bootstrapText);
}

function statusPresentation(t: ReturnType<typeof useTranslation>['t'], status: ConsoleStatus) {
  switch (status) {
    case 'running':
      return {
        label: t('sync.status.running', 'Running'),
        description: t('sync.description.running', 'Streaming live output from the task.'),
        icon: <LoaderCircle className="size-3.5 animate-spin" />,
        badgeClassName:
          'border-emerald-500/20 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
        panelClassName: 'ring-1 ring-emerald-500/15',
      };
    case 'success':
      return {
        label: t('sync.status.completed', 'Completed'),
        description: t('sync.description.completed', 'The task finished successfully.'),
        icon: <CheckCircle2 className="size-3.5" />,
        badgeClassName:
          'border-emerald-500/20 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
        panelClassName: 'ring-1 ring-emerald-500/20',
      };
    case 'error':
      return {
        label: t('sync.status.failed', 'Failed'),
        description: t('sync.description.failed', 'The task ended with an error.'),
        icon: <ServerCrash className="size-3.5" />,
        badgeClassName:
          'border-destructive/20 bg-destructive/10 text-destructive dark:text-red-300',
        panelClassName: 'ring-1 ring-destructive/20',
      };
    default:
      return {
        label: t('sync.status.idle', 'Idle'),
        description: t('sync.description.idle', 'Ready to display task output.'),
        icon: <TerminalSquare className="size-3.5" />,
        badgeClassName:
          'border-zinc-500/20 bg-zinc-500/10 text-zinc-700 dark:text-zinc-300',
        panelClassName: 'ring-1 ring-zinc-500/10',
      };
  }
}

function attachTaskStream(
  commandName: string,
  processId: string,
  {
    active,
    setLines,
    setRunning,
    setStatus,
    setActiveTask,
    setAborting,
    bootstrapText,
    doneText,
    failedText,
    abortedText,
    onFinished,
  }: {
    active: () => boolean;
    setLines: Dispatch<SetStateAction<LogLine[]>>;
    setRunning: (v: boolean) => void;
    setStatus: (v: ConsoleStatus) => void;
    setActiveTask: (v: CommandTaskRef | null) => void;
    setAborting: (v: boolean) => void;
    bootstrapText: string;
    doneText: string;
    failedText: string;
    abortedText: string;
    onFinished?: () => void;
  },
) {
  const finish = (status: ConsoleStatus) => {
    setRunning(false);
    setAborting(false);
    setActiveTask(null);
    setStatus(status);
    onFinished?.();
  };

  const handleEvent = (eventType: 'log' | 'done' | 'error', payload: TaskStreamPayload) => {
    if (!active()) return;

    const time = payload.time || new Date().toLocaleTimeString();

    if (eventType === 'done') {
      const message = (payload.message ?? '').trim();
      setLines((prev) => {
        let next = prev;
        const shouldDumpMessage =
          message.length > 0 &&
          message !== GENERIC_DONE_MESSAGE &&
          !hasScriptLogLines(prev, bootstrapText);
        if (shouldDumpMessage) {
          next = appendOutputLines(next, time, message);
        }
        return appendOutputLines(next, time, doneText, 'success');
      });
      finish('success');
      return;
    }

    const raw = payload.text ?? payload.message ?? '';
    const text = eventType === 'error' && raw === 'cancelled' ? abortedText : raw;
    const lineType = eventType === 'log' ? undefined : 'error';
    setLines((prev) => appendOutputLines(prev, time, text, lineType));
    if (eventType === 'error') {
      finish('error');
    }
  };

  return listenToTaskStream(getCommandTaskStreamUrl(commandName, processId), handleEvent, () => {
    if (!active()) return;
    setLines((prev) => appendOutputLines(prev, new Date().toLocaleTimeString(), failedText, 'error'));
    finish('error');
  });
}

function resolveTarget(
  syncTarget?: SyncItemParams,
  commandTask?: CommandTaskRef,
  history?: ConsoleHistory,
) {
  return history?.syncTarget ?? syncTarget ?? commandTask?.syncTarget;
}

function buildBootstrapText(
  t: ReturnType<typeof useTranslation>['t'],
  target: SyncItemParams | undefined,
  commandName: string,
) {
  if (target) {
    return `${t('sync.inProgress')} ${target.base}/${target.category}/${target.item}`;
  }
  return t('sync.starting', {
    name: commandName,
    defaultValue: `Running ${commandName}...`,
  });
}

export function ConsoleDialog({
  open,
  onOpenChange,
  syncTarget,
  commandTask,
  history,
  onFinished,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  syncTarget?: SyncItemParams;
  commandTask?: CommandTaskRef;
  history?: ConsoleHistory;
  onFinished?: () => void;
}) {
  const { t, i18n } = useTranslation();
  const [lines, setLines] = useState<LogLine[]>([]);
  const [running, setRunning] = useState(false);
  const [status, setStatus] = useState<ConsoleStatus>('idle');
  const [isMaximized, setIsMaximized] = useState(false);
  const [activeTask, setActiveTask] = useState<CommandTaskRef | null>(null);
  const [aborting, setAborting] = useState(false);
  const bottomRef = useRef<HTMLDivElement>(null);
  const onFinishedRef = useRef(onFinished);
  onFinishedRef.current = onFinished;

  const displayTarget = resolveTarget(syncTarget, commandTask, history);
  const displayCommandName = history?.name || commandTask?.name || (syncTarget ? 'sync' : '');

  useEffect(() => {
    if (!open) return;

    let active = true;
    let cleanupStream: (() => void) | undefined;

    setLines([]);
    setActiveTask(null);
    setAborting(false);

    if (history) {
      const time = history.lastRunAt
        ? new Date(history.lastRunAt).toLocaleString(i18n.language)
        : new Date().toLocaleTimeString();
      const bootstrap = t('tool.schedule.lastResultBootstrap', {
        time,
        defaultValue: `Last run ${time}`,
      });
      let next: LogLine[] = [{ time: new Date().toLocaleTimeString(), text: bootstrap }];
      next = appendOutputLines(
        next,
        new Date().toLocaleTimeString(),
        getHistoryOutput(history.output, history.message, history.status),
        history.output === undefined && history.status === 'error' ? 'error' : undefined,
      );
      const message = getHistoryMessageToAppend(history.output, history.message, history.status);
      if (message !== undefined) {
        next = appendOutputLines(next, new Date().toLocaleTimeString(),
          message === 'cancelled' ? t('sync.aborted') : message,
          history.status === 'error' ? 'error' : undefined);
      }
      if (history.status === 'ok') {
        next = appendOutputLines(next, new Date().toLocaleTimeString(), t('sync.success', 'Completed'), 'success');
      } else if (!history.message.trim()) {
        next = appendOutputLines(next, new Date().toLocaleTimeString(), t('sync.failed', 'Failed'), 'error');
      }
      setLines(next);
      setRunning(false);
      setStatus(history.status === 'ok' ? 'success' : 'error');
      return () => {
        active = false;
        setStatus('idle');
      };
    }

    setRunning(true);
    setStatus('running');

    const target = resolveTarget(syncTarget, commandTask);
    const commandName = commandTask?.name || 'sync';
    const bootstrapText = buildBootstrapText(t, target, commandName);

    const streamOpts = {
      active: () => active,
      setLines,
      setRunning,
      setStatus,
      setActiveTask,
      setAborting,
      bootstrapText,
      doneText: t('sync.success', 'Completed'),
      failedText: t('sync.failed', 'Failed'),
      abortedText: t('sync.aborted', 'Aborted'),
      onFinished: () => onFinishedRef.current?.(),
    };

    if (commandTask?.processId && commandTask.name) {
      setLines([{ time: new Date().toLocaleTimeString(), text: bootstrapText }]);
      setActiveTask({ name: commandTask.name, processId: commandTask.processId });
      cleanupStream = attachTaskStream(commandTask.name, commandTask.processId, streamOpts);
    } else if (syncTarget) {
      (async () => {
        setLines([{ time: new Date().toLocaleTimeString(), text: bootstrapText }]);

        const res = await startCommandTask('sync', syncTarget);
        if (!active) return;

        if (!res.success || !res.data?.processId) {
          const finishTime = new Date().toLocaleTimeString();
          setLines((prev) =>
            appendOutputLines(prev, finishTime, res.message ?? t('sync.failed'), 'error'),
          );
          setRunning(false);
          setStatus('error');
          return;
        }

        setActiveTask({ name: 'sync', processId: res.data.processId });
        cleanupStream = attachTaskStream('sync', res.data.processId, streamOpts);
      })();
    } else {
      setRunning(false);
      setStatus('idle');
      return;
    }

    return () => {
      active = false;
      cleanupStream?.();
      setActiveTask(null);
      setAborting(false);
      setStatus('idle');
    };
  }, [open, syncTarget, commandTask, history, t, i18n.language]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ block: 'end' });
  }, [lines]);

  useEffect(() => {
    if (!open) {
      setIsMaximized(false);
    }
  }, [open]);

  const handleAbort = async () => {
    if (!activeTask || aborting || !running) return;
    setAborting(true);
    const res = await cancelCommandTask(activeTask.name, activeTask.processId);
    if (!res.success) {
      setAborting(false);
      toast.error(res.message ?? t('toast.operationFailed'));
    }
  };

  const presentation = statusPresentation(t, status);
  const maximizeLabel = t(isMaximized ? 'sync.restore' : 'sync.maximize', isMaximized ? 'Restore' : 'Maximize');
  const closeLabel = t('common.close');
  const commandTitle = displayCommandName || t('sync.consoleLabel', 'Task Console');
  const paramsSource = history ?? commandTask;
  const path = paramsSource?.path?.trim() || '';
  const base = paramsSource?.base?.trim() || displayTarget?.base?.trim() || '';
  const category = paramsSource?.category?.trim() || displayTarget?.category?.trim() || '';
  const item = paramsSource?.item?.trim() || displayTarget?.item?.trim() || '';
  const extraArgs = paramsSource?.extraArgs ?? [];
  const paramTags = [
    path ? { key: 'path', label: t('tool.schedule.paramPath', 'Path'), value: path } : null,
    base ? { key: 'base', label: t('sync.target.base', 'Base'), value: base } : null,
    category ? { key: 'category', label: t('sync.target.category', 'Category'), value: category } : null,
    item ? { key: 'item', label: t('sync.target.item', 'Item'), value: item } : null,
    ...extraArgs
      .filter((arg) => arg.name?.trim() || arg.value?.trim())
      .map((arg, i) => ({
        key: `extra-${i}`,
        label: arg.name?.trim() || undefined,
        value: arg.value?.trim() || '',
      })),
  ].filter((tag): tag is { key: string; label: string | undefined; value: string } => Boolean(tag?.value));

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        showCloseButton={false}
        onInteractOutside={(e) => e.preventDefault()}
        onEscapeKeyDown={(e) => e.preventDefault()}
        className={cn(
          'flex h-[calc(100svh-1rem)] w-[calc(100vw-1rem)] max-w-3xl min-w-0 flex-col gap-0 overflow-hidden rounded-lg border-border/40 bg-background/95 p-0 shadow-2xl backdrop-blur-md sm:rounded-xl md:h-auto md:max-h-[calc(100svh-2rem)] md:w-[calc(100vw-2rem)]',
          isMaximized &&
            'h-[100svh] w-screen max-w-none rounded-none border-0 sm:rounded-none md:h-[100svh] md:max-h-none md:w-screen md:max-w-none',
        )}
      >
        <DialogHeader className="min-w-0 shrink-0 gap-0 space-y-0 border-b border-border/40 bg-linear-to-br from-zinc-50/80 via-background to-zinc-100/50 px-4 py-2.5 text-left dark:from-zinc-950/80 dark:via-background dark:to-zinc-900/50 sm:px-5 sm:py-3">
          <div className="flex min-w-0 items-center justify-between gap-3">
            <div className="flex min-w-0 items-center gap-2 text-[10px] font-semibold uppercase tracking-[0.18em] text-zinc-400 dark:text-zinc-500 sm:text-[11px] sm:tracking-[0.24em]">
              <TerminalSquare className="size-3.5 shrink-0" />
              <span className="truncate">{t('sync.consoleLabel', 'Task Console')}</span>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <Badge
                variant="outline"
                title={presentation.description}
                className={cn(
                  'flex max-w-full items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-semibold uppercase tracking-wide shadow-sm',
                  presentation.badgeClassName,
                )}
              >
                {presentation.icon}
                <span className="truncate">{presentation.label}</span>
              </Badge>
              <div className="flex items-center gap-0.5 rounded-md border border-border/50 bg-background/80 p-0.5 shadow-sm shadow-black/5 backdrop-blur-md dark:bg-zinc-950/70">
                <button
                  type="button"
                  aria-label={maximizeLabel}
                  title={maximizeLabel}
                  onClick={() => setIsMaximized((prev) => !prev)}
                  className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                >
                  {isMaximized ? (
                    <Minimize2 className="size-3.5" />
                  ) : (
                    <Maximize2 className="size-3.5" />
                  )}
                </button>
                <button
                  type="button"
                  aria-label={closeLabel}
                  title={closeLabel}
                  onClick={() => onOpenChange(false)}
                  className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                >
                  <X className="size-3.5" />
                </button>
              </div>
            </div>
          </div>
        </DialogHeader>

        <div className="flex w-full min-w-0 shrink-0 flex-wrap items-end gap-x-2 gap-y-1.5 border-b border-border/40 px-4 py-2.5 sm:px-5 sm:py-3">
          <DialogTitle className="shrink-0 text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-50 sm:text-xl">
            {commandTitle}
          </DialogTitle>
          {paramTags.map((tag) => (
            <Badge
              key={tag.key}
              variant="outline"
              title={tag.label ? `${tag.label}: ${tag.value}` : tag.value}
              className="inline-flex h-5 max-w-full min-w-0 items-center justify-center gap-1 rounded-md border-border/60 bg-card/60 px-1.5 py-0 font-mono text-[11px] font-medium leading-none text-muted-foreground"
            >
              {tag.label ? (
                <span className="inline-flex shrink-0 items-center text-[11px] leading-none text-zinc-400 dark:text-zinc-500">
                  {tag.label}
                </span>
              ) : null}
              <span className="inline-flex min-w-0 items-center truncate text-[11px] leading-none">
                {tag.value}
              </span>
            </Badge>
          ))}
        </div>

        <div
          className={cn(
            'flex min-h-0 min-w-0 flex-1 px-3 py-3 md:block md:flex-none md:px-6 md:py-4.5',
            isMaximized && 'md:flex md:flex-1',
          )}
        >
          <div
            className={cn(
              'flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-lg border border-zinc-800/80 bg-zinc-950 shadow-[inset_0_1px_0_rgba(255,255,255,0.03)] sm:rounded-xl md:block md:flex-none',
              isMaximized && 'md:flex md:flex-1 md:flex-col',
              presentation.panelClassName,
            )}
          >
            <div className="flex shrink-0 items-center justify-between border-b border-zinc-800/80 bg-zinc-900/90 px-3 py-2 sm:px-4">
              <div className="flex items-center gap-2">
                <span className="size-2 rounded-full bg-red-400/80" />
                <span className="size-2 rounded-full bg-amber-400/80" />
                <span className="size-2 rounded-full bg-emerald-400/80" />
              </div>
              <div className="font-mono text-[9px] uppercase tracking-[0.18em] text-zinc-500 sm:text-[10px] sm:tracking-[0.24em]">
                {t('sync.consoleLabel', 'Task Console')}
              </div>
            </div>

            <ScrollArea
              showHorizontalScrollbar
              className={cn(
                'min-h-0 min-w-0 max-w-full flex-1 font-mono text-[11px] sm:text-xs md:h-[24rem] md:flex-none',
                isMaximized && 'md:h-auto md:flex-1',
              )}
            >
              <div className="w-max min-w-full space-y-0.5 px-2.5 pt-2.5 pb-4 sm:px-4 sm:pt-3">
                {lines.map((line, i) => (
                  <div
                    key={`${line.time}-${i}`}
                    className={cn(
                      'grid min-w-full grid-cols-[56px_max-content] gap-1.5 rounded-md px-1.5 py-px sm:grid-cols-[68px_max-content] sm:gap-2 sm:px-2',
                      i % 2 === 0 ? 'bg-white/[0.015]' : 'bg-transparent',
                    )}
                  >
                    <div className="pt-0.5 text-[9px] font-medium tracking-wide text-zinc-500 sm:text-[10px]">
                      {line.time}
                    </div>
                    <div
                      className={cn(
                        'whitespace-pre leading-4 text-zinc-200',
                        line.type === 'success' && 'text-emerald-300',
                        line.type === 'error' && 'text-red-300',
                      )}
                    >
                      {line.text}
                    </div>
                  </div>
                ))}

                {running && (
                  <div className="grid min-w-full grid-cols-[56px_max-content] gap-1.5 rounded-md bg-white/[0.015] px-1.5 py-px sm:grid-cols-[68px_max-content] sm:gap-2 sm:px-2">
                    <div className="pt-0.5 text-[9px] font-medium tracking-wide text-zinc-500 sm:text-[10px]">
                      {new Date().toLocaleTimeString()}
                    </div>
                    <div className="flex items-center gap-2 whitespace-pre text-zinc-400">
                      <LoaderCircle className="size-3.5 animate-spin" />
                      <span>{t('sync.inProgress')}</span>
                    </div>
                  </div>
                )}
                <div ref={bottomRef} />
              </div>
            </ScrollArea>
          </div>
        </div>

        <div className="flex shrink-0 flex-row justify-end gap-2 border-t border-border/40 bg-zinc-50/60 px-4 py-3 dark:bg-zinc-950/20 md:px-6 md:py-3.5">
          {running && activeTask ? (
            <Button
              variant="destructive"
              disabled={aborting}
              onClick={() => void handleAbort()}
              className="inline-flex min-w-24 items-center justify-center gap-1.5 px-4 text-xs font-medium"
            >
              {aborting ? (
                <LoaderCircle className="size-3.5 animate-spin" />
              ) : (
                <Square className="size-3.5 fill-current" />
              )}
              {t('sync.abort', 'Abort')}
            </Button>
          ) : null}
          <Button
            variant="outline"
            onClick={() => onOpenChange(false)}
            className="inline-flex min-w-24 items-center justify-center gap-1.5 px-4 text-xs font-medium"
          >
            <X className="size-3.5" />
            {t('common.close')}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
