import { Button } from '@/components/ui/button'
import { usePageTitle } from '@/hooks/use-page-title-context'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'

export default function NotFoundPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [seconds, setSeconds] = useState(5)

  usePageTitle(t('notFound.title'))

  useEffect(() => {
    if (seconds <= 0) {
      navigate('/items', { replace: true })
      return
    }
    const timer = setTimeout(() => setSeconds((s) => s - 1), 1000)
    return () => clearTimeout(timer)
  }, [seconds, navigate])

  return (
    <div className="flex min-h-[60vh] flex-1 flex-col items-center justify-center gap-4 text-center">
      <div className="text-7xl font-bold tracking-tight text-muted-foreground/40">404</div>
      <div className="text-lg font-medium text-foreground">{t('notFound.title')}</div>
      <p className="text-sm text-muted-foreground">{t('notFound.description')}</p>
      <p className="text-sm text-muted-foreground">{t('notFound.redirecting', { seconds })}</p>
      <Button asChild>
        <Link to="/items" replace>{t('notFound.backHome')}</Link>
      </Button>
    </div>
  )
}
