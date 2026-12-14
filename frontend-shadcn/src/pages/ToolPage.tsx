import { getPcStatsStreamUrl, shutdown } from '@/api/cmd';
import { MonitorChart } from '@/components/MonitorChart';
import { PageHeader } from '@/components/common/PageHeader';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { Power, RotateCcw, Activity, Loader2, Wrench } from 'lucide-react';

type StreamSample = { time?: string; cpu?: number; uploadSpeed?: number; downloadSpeed?: number };

function PowerConfirmButton({
  confirmMessage,
  disabled,
  loading,
  loadingLabel,
  label,
  icon,
  variant,
  className,
  onConfirm,
}: {
  confirmMessage: string;
  disabled?: boolean;
  loading?: boolean;
  loadingLabel: string;
  label: string;
  icon: ReactNode;
  variant: 'destructive' | 'outline';
  className?: string;
  onConfirm: () => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant={variant}
          disabled={disabled}
          className={cn(
            'h-10 text-xs font-semibold px-4 flex items-center gap-2',
            className,
          )}
        >
          {loading ? (
            <>
              <Loader2 className="size-3.5 animate-spin" />
              {loadingLabel}
            </>
          ) : (
            <>
              {icon}
              {label}
            </>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="center"
        sideOffset={10}
        className="relative w-72 overflow-visible rounded-xl border border-border/40 p-4 shadow-lg"
      >
        <span
          aria-hidden
          className="pointer-events-none absolute left-1/2 -bottom-[5px] size-2.5 -translate-x-1/2 rotate-45 border-r border-b border-border/40 bg-popover"
        />
        <div className="flex items-start gap-2.5">
          <span
            aria-hidden
            className="mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full bg-amber-500 text-[11px] font-bold leading-none text-white"
          >
            !
          </span>
          <div className="min-w-0 space-y-1.5">
            <p className="text-sm font-semibold text-foreground">{t('tool.power.confirmTitle')}</p>
            <p className="text-xs leading-relaxed text-muted-foreground">{confirmMessage}</p>
          </div>
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 rounded-md px-3 text-xs font-medium"
            onClick={() => setOpen(false)}
          >
            {t('tool.power.confirmNo')}
          </Button>
          <Button
            type="button"
            size="sm"
            className="h-8 rounded-md px-3 text-xs font-medium"
            onClick={() => {
              setOpen(false);
              onConfirm();
            }}
          >
            {t('tool.power.confirmYes')}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

export default function ToolPage() {
  const { t } = useTranslation();
  const [loading, setLoading] = useState('');
  const loadingTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  usePageTitle(t('breadcrumb.toolbox'));
  const [showMonitor, setShowMonitor] = useState(false);
  const [cpuSample, setCpuSample] = useState<{ time: string; value: number }>();
  const [networkSample, setNetworkSample] = useState<{ time: string; value: Record<string, number> }>();

  useEffect(() => () => clearTimeout(loadingTimerRef.current), []);

  const handleShutdown = async (restart: boolean) => {
    const key = restart ? 'restart' : 'shutdown';
    clearTimeout(loadingTimerRef.current);
    setLoading(key);
    try {
      const res = await shutdown(restart);
      if (res.success) toast.success(t('toast.commandSent'));
      else toast.error(res.message ?? t('toast.operationFailed'));
    } catch {
      toast.error(t('toast.apiUnreachable'));
    } finally {
      loadingTimerRef.current = setTimeout(() => setLoading(''), 1000);
    }
  };

  useEffect(() => {
    if (!showMonitor) return;
    const streamUrl = getPcStatsStreamUrl();
    let active = true;
    const es = new EventSource(streamUrl, { withCredentials: true });

    const onMessage = (event: MessageEvent) => {
      let data: StreamSample;
      try { data = JSON.parse(event.data); } catch { return; }
      if (!active || !data.time) return;
      setCpuSample({ time: data.time, value: data.cpu ?? 0 });
      setNetworkSample({
        time: data.time,
        value: { uploadSpeed: data.uploadSpeed ?? 0, downloadSpeed: data.downloadSpeed ?? 0 },
      });
    };

    es.onmessage = onMessage;
    es.onerror = () => {
      if (!active) return;
      active = false;
      es.close();
      setShowMonitor(false);
      toast.error(t('toast.monitorDisconnected'));
    };

    return () => { active = false; es.close(); };
  }, [showMonitor, t]);

  return (
    <div className="space-y-6 animate-fade-in-up">
      <PageHeader
        title={t('tool.pageTitle')}
        description={t('tool.pageDescription')}
        icon={<Wrench className="size-6 text-primary" />}
      />

      <div className="grid gap-6 md:grid-cols-2">
        {/* Power Control Card */}
        <Card className="border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl overflow-hidden">
          <CardHeader className="pb-4">
            <div className="flex items-center gap-2 text-xs font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">
              <Power className="size-4 text-red-500" />
              <span>{t('tool.power.section')}</span>
            </div>
            <CardTitle className="text-lg font-semibold tracking-tight mt-1">{t('tool.power.title')}</CardTitle>
            <CardDescription>{t('tool.power.description')}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex flex-wrap gap-3">
              <PowerConfirmButton
                variant="destructive"
                disabled={!!loading}
                loading={loading === 'shutdown'}
                loadingLabel={t('tool.power.shuttingDown')}
                label={t('tool.power.safeShutdown')}
                icon={<Power className="size-3.5" />}
                confirmMessage={t('tool.power.confirmShutdown')}
                className="shadow-none hover:shadow-[0_16px_30px_var(--destructive-shadow)] data-[state=open]:shadow-[0_16px_30px_var(--destructive-shadow)] active:shadow-[0_8px_18px_var(--destructive-shadow)]"
                onConfirm={() => void handleShutdown(false)}
              />
              <PowerConfirmButton
                variant="outline"
                disabled={!!loading}
                loading={loading === 'restart'}
                loadingLabel={t('tool.power.restarting')}
                label={t('tool.power.restart')}
                icon={<RotateCcw className="size-3.5" />}
                confirmMessage={t('tool.power.confirmRestart')}
                className="border-red-200 dark:border-red-900/30 text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-950/20 shadow-none hover:shadow-[0_16px_30px_var(--destructive-shadow)] data-[state=open]:shadow-[0_16px_30px_var(--destructive-shadow)] active:shadow-[0_8px_18px_var(--destructive-shadow)]"
                onConfirm={() => void handleShutdown(true)}
              />
            </div>
          </CardContent>
        </Card>

        {/* System Monitor Control Card */}
        <Card className="border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl overflow-hidden">
          <CardHeader className="pb-4">
            <div className="flex items-center gap-2 text-xs font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">
              <Activity className="size-4 text-indigo-500" />
              <span>{t('tool.monitor.section')}</span>
            </div>
            <CardTitle className="text-lg font-semibold tracking-tight mt-1">{t('tool.monitor.title')}</CardTitle>
            <CardDescription>{t('tool.monitor.description')}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex items-center gap-3 rounded-lg border border-border/60 bg-background/50 px-4 h-12 text-xs shadow-none">
              <Switch checked={showMonitor} onCheckedChange={setShowMonitor} className="scale-90" id="monitor-toggle" />
              <Label htmlFor="monitor-toggle" className="cursor-pointer font-semibold text-zinc-700 dark:text-zinc-300 flex items-center gap-2">
                {showMonitor ? (
                  <>
                    <span className="relative flex h-2 w-2">
                      <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75"></span>
                      <span className="relative inline-flex rounded-full h-2 w-2 bg-emerald-500"></span>
                    </span>
                    {t('tool.monitor.active')}
                  </>
                ) : (
                  t('tool.monitor.enable')
                )}
              </Label>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Real-time Charts Grid */}
      {showMonitor && (
        <div className="grid gap-6 md:grid-cols-2 animate-fade-in">
          <div className="rounded-xl border border-border/40 bg-card/30 p-1 shadow-sm backdrop-blur-sm overflow-hidden">
            <MonitorChart
              title={t('tool.chart.cpu')}
              sample={cpuSample}
              min={0}
              max={100}
              xAxisTitle={t('tool.monitor.xAxis')}
              valueFormatter={(v) => `${v.toFixed(1)}%`}
            />
          </div>
          <div className="rounded-xl border border-border/40 bg-card/30 p-1 shadow-sm backdrop-blur-sm overflow-hidden">
            <MonitorChart
              title={t('tool.chart.network')}
              sample={networkSample}
              autoScaleY
              xAxisTitle={t('tool.monitor.xAxis')}
              metrics={[
                { key: 'uploadSpeed', label: t('tool.chart.uploadSpeed'), color: 'rgb(99, 102, 241)', fillColor: 'rgba(99, 102, 241, 0.1)' },
                { key: 'downloadSpeed', label: t('tool.chart.downloadSpeed'), color: 'rgb(16, 185, 129)', fillColor: 'rgba(16, 185, 129, 0.1)' },
              ]}
              valueFormatter={(v) => `${v.toFixed(2)} MB/s`}
            />
          </div>
        </div>
      )}
    </div>
  );
}
