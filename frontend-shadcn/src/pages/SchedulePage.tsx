import { SchedulePanel } from '@/components/SchedulePanel';
import { PageHeader } from '@/components/common/PageHeader';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { CalendarClock } from 'lucide-react';
import { useTranslation } from 'react-i18next';

export default function SchedulePage() {
  const { t } = useTranslation();
  usePageTitle(t('breadcrumb.schedules'));

  return (
    <div className="space-y-6 animate-fade-in-up">
      <PageHeader
        title={t('schedule.pageTitle')}
        description={t('schedule.pageDescription')}
        icon={<CalendarClock className="size-6 text-primary" />}
      />
      <SchedulePanel />
    </div>
  );
}
