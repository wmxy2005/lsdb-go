import { SchedulePanel } from '@/components/SchedulePanel';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { useTranslation } from 'react-i18next';

export default function SchedulePage() {
  const { t } = useTranslation();
  usePageTitle(t('breadcrumb.schedules'));

  return (
    <div className="animate-fade-in-up">
      <SchedulePanel />
    </div>
  );
}
