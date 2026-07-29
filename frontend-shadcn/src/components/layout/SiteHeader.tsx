import { LanguageToggle } from "@/components/common/LanguageToggle"

import { ThemeToggle } from "@/components/common/ThemeToggle"

import { Avatar, AvatarFallback } from "@/components/ui/avatar"

import { Button } from "@/components/ui/button"

import { Input } from "@/components/ui/input"

import { cn } from "@/lib/utils"

import {

  DropdownMenu,

  DropdownMenuContent,

  DropdownMenuItem,

  DropdownMenuSeparator,

  DropdownMenuTrigger,

} from "@/components/ui/dropdown-menu"

import { Separator } from "@/components/ui/separator"

import { SidebarTrigger } from "@/components/ui/sidebar"

import { useAuth } from "@/hooks/use-auth"

import { usePageBreadcrumbLabel } from "@/hooks/use-page-title-context"

import { Logo } from "@/components/Logo"

import { BarChart3, CalendarClock, ChevronDown, KeyRound, LogOut, Search, X } from "lucide-react"

import { useEffect, useMemo, useRef, useState } from "react"

import { useTranslation } from "react-i18next"

import { Link, useLocation, useNavigate } from "react-router-dom"

import { CommandMenu } from "./CommandMenu"

import { buildItemsKeywordSearch } from "@/lib/items-page-cache"

import { addSearchHistoryEntry, clearSearchHistory, loadSearchHistory, removeSearchHistoryEntry } from "@/lib/search-history"

import { SearchHistoryDropdown } from "./SearchHistoryDropdown"

import { useCmdFeatureVisible } from "@/hooks/use-cmd-feature"



export function SiteHeader() {

  const { t } = useTranslation()

  const showCmdFeatures = useCmdFeatureVisible()

  const { isAuthenticated, user, logout } = useAuth()

  const location = useLocation()

  const navigate = useNavigate()

  const dynamicBreadcrumbLabel = usePageBreadcrumbLabel()

  const [commandMenuOpen, setCommandMenuOpen] = useState(false)

  const [headerKeyword, setHeaderKeyword] = useState("")

  const [headerSearchFocused, setHeaderSearchFocused] = useState(false)

  const headerInputRef = useRef<HTMLInputElement>(null)

  const headerSearchActive = headerSearchFocused || headerKeyword.length > 0

  const [searchHistory, setSearchHistory] = useState<string[]>([])

  const visibleHistory = useMemo(() => {

    const kw = headerKeyword.trim().toLowerCase()

    if (!kw) return searchHistory

    return searchHistory.filter(

      (entry) => entry.toLowerCase().includes(kw) && entry.toLowerCase() !== kw,

    )

  }, [headerKeyword, searchHistory])

  const showHistory = headerSearchFocused && visibleHistory.length > 0



  const handleHeaderSearch = (e: React.FormEvent) => {

    e.preventDefault()

    const kw = headerKeyword.trim()

    if (kw) {

      setSearchHistory(addSearchHistoryEntry(kw))

      navigate(`/items${buildItemsKeywordSearch(kw)}`)

      headerInputRef.current?.blur()

    } else setCommandMenuOpen(true)

  }

  const handleHistorySelect = (kw: string) => {

    setHeaderKeyword(kw)

    setSearchHistory(addSearchHistoryEntry(kw))

    navigate(`/items${buildItemsKeywordSearch(kw)}`)

    headerInputRef.current?.blur()

  }

  const handleHistoryRemove = (kw: string) => {

    setSearchHistory(removeSearchHistoryEntry(kw))

  }

  const handleHistoryClear = () => {

    clearSearchHistory()

    setSearchHistory([])

  }

  const handleHeaderClear = () => {

    setHeaderKeyword("")

    headerInputRef.current?.focus()

  }



  const topNavigation = useMemo(

    () => [

      { name: t("nav.items"), href: "/items" },

      ...(showCmdFeatures

        ? [

            { name: t("nav.tools"), href: "/tool" },

            { name: t("nav.speedTest"), href: "/speedTest" },

            { name: t("nav.transfer"), href: "/transfer" },

          ]

        : []),

    ],

    [t, showCmdFeatures],

  )



  const handleLogout = async () => {

    await logout()

  }



  useEffect(() => {

    const handleKeyDown = (e: KeyboardEvent) => {

      if ((e.metaKey || e.ctrlKey) && e.key === "k") {

        e.preventDefault()

        setCommandMenuOpen((prev) => !prev)

      }

    }

    window.addEventListener("keydown", handleKeyDown)

    return () => window.removeEventListener("keydown", handleKeyDown)

  }, [])



  const breadcrumbs = useMemo(() => {

    const paths = location.pathname.split("/").filter(Boolean)

    const crumbs = [{ name: t("breadcrumb.console"), href: "/" }]



    if (paths.length === 0) {

      crumbs.push({ name: t("breadcrumb.overview"), href: "/" })

    } else if (paths[0] === "items") {

      crumbs.push({ name: t("breadcrumb.itemsList"), href: "/items" })

      if (paths[1] === "role") {

        crumbs.push({ name: t("breadcrumb.roleManagement"), href: "/items/role" })

      } else if (paths[1]) {

        crumbs.push({ name: t("breadcrumb.itemDetail"), href: `/items/${paths[1]}` })

      }

    } else if (paths[0] === "tool") {

      crumbs.push({ name: t("breadcrumb.toolbox"), href: "/tool" })

    } else if (paths[0] === "schedules") {

      crumbs.push({ name: t("breadcrumb.schedules"), href: "/schedules" })

    } else if (paths[0] === "speedTest") {

      crumbs.push({ name: t("breadcrumb.speedTest"), href: "/speedTest" })

    } else if (paths[0] === "transfer") {

      crumbs.push({ name: t("breadcrumb.transfer"), href: "/transfer" })

    }

    if (dynamicBreadcrumbLabel && paths[0] === "items" && crumbs.length > 0) {
      const last = crumbs[crumbs.length - 1]
      crumbs[crumbs.length - 1] = { ...last, name: dynamicBreadcrumbLabel }
    }

    return crumbs

  }, [location.pathname, t, dynamicBreadcrumbLabel])



  return (

    <header className="sticky shrink-0 top-0 z-30 flex h-14 w-full items-center gap-4 border-b border-border/40 bg-background/80 px-4 backdrop-blur-md md:px-6 transition-colors duration-300">

      <SidebarTrigger className="-ml-1 h-8 w-8 rounded-lg hover:bg-zinc-100 dark:hover:bg-zinc-800/60 text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100 lg:hidden" />

      <Separator orientation="vertical" className="mr-2 h-4 opacity-40 lg:hidden" />



      <Link to="/" className="hidden lg:flex items-center mr-4 shrink-0" aria-label="LSDB">

        <Logo />

      </Link>



      <div className="flex flex-1 items-center gap-4 md:gap-8">

        <nav className="hidden lg:flex items-center gap-6 text-sm font-medium mr-6">

          {topNavigation.map((item) => {

            const isActive =

              item.href === "/items"

                ? location.pathname === "/items" || location.pathname.startsWith("/items/")

                : location.pathname === item.href

            return (

              <Link

                key={item.href}

                to={item.href}

                className={`transition-colors hover:text-foreground relative py-1 ${

                  isActive ? "text-foreground font-semibold" : "text-muted-foreground"

                }`}

              >

                {item.name}

                {isActive && (

                  <span className="absolute bottom-0 left-0 right-0 h-0.5 bg-primary rounded-full" />

                )}

              </Link>

            )

          })}

        </nav>



        <nav className="hidden items-center gap-1.5 text-xs font-medium text-muted-foreground md:flex lg:hidden">

          {breadcrumbs.map((crumb, index) => (

            <div key={crumb.href} className="flex items-center gap-1.5">

              {index > 0 && <span className="text-zinc-400 dark:text-zinc-600">/</span>}

              <Link

                to={crumb.href}

                className={`transition-colors hover:text-foreground whitespace-nowrap ${

                  index === breadcrumbs.length - 1

                    ? "text-zinc-900 dark:text-zinc-100 font-semibold truncate max-w-[200px]"

                    : "text-zinc-400 dark:text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100 shrink-0"

                }`}

              >

                {crumb.name}

              </Link>

            </div>

          ))}

        </nav>



        <div className="flex flex-1 items-center justify-end gap-2 md:justify-start">

          {isAuthenticated && (

            <form onSubmit={handleHeaderSearch} role="search" className="relative w-full max-w-sm md:w-40 lg:w-64">

              <div

                className={cn(

                  "absolute top-1/2 z-10 flex -translate-y-1/2 items-center gap-1 transition-all duration-200",

                  headerSearchActive

                    ? "left-full translate-x-[calc(-100%-0.25rem)]"

                    : "left-1 translate-x-0",

                )}

              >

                {headerKeyword && (

                  <button

                    type="button"

                    tabIndex={-1}

                    aria-label={t("common.clear")}

                    onMouseDown={(e) => e.preventDefault()}

                    onClick={handleHeaderClear}

                    className="flex size-5 items-center justify-center rounded-full text-muted-foreground/70 transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"

                  >

                    <X className="size-3.5" />

                  </button>

                )}

                <button

                  type="submit"

                  aria-label={t("search.submit")}

                  onMouseDown={(e) => e.preventDefault()}

                  className={cn(

                    "flex h-7 items-center overflow-hidden rounded-md text-zinc-400 transition-all duration-200 hover:bg-zinc-200/70 hover:text-zinc-700 dark:hover:bg-zinc-700/70 dark:hover:text-zinc-100",

                    headerSearchActive ? "gap-1 px-2 text-xs" : "gap-0 px-[7px]",

                  )}

                >

                  <Search className="h-3.5 w-3.5 shrink-0" />

                  <span

                    className={cn(

                      "overflow-hidden whitespace-nowrap transition-all duration-200",

                      headerSearchActive ? "max-w-16 opacity-100" : "max-w-0 opacity-0",

                    )}

                  >

                    {t("search.submit")}

                  </span>

                </button>

              </div>

              <Input

                ref={headerInputRef}

                value={headerKeyword}

                onChange={(e) => setHeaderKeyword(e.target.value)}

                onFocus={() => {

                  setHeaderSearchFocused(true)

                  setSearchHistory(loadSearchHistory())

                }}

                onBlur={() => setHeaderSearchFocused(false)}

                onKeyDown={(e) => {

                  if (e.key === "Escape") headerInputRef.current?.blur()

                }}

                placeholder={t("search.placeholder")}

                className={cn(

                  "h-9 w-full rounded-lg border-border/60 bg-zinc-50/50 dark:bg-zinc-900/30 text-xs transition-[padding] duration-200",

                  headerSearchActive ? "pl-3" : "pl-9",

                  headerKeyword

                    ? "pr-24"

                    : headerSearchFocused

                      ? "pr-20"

                      : "sm:pr-12",

                )}

              />

              {!headerKeyword && !headerSearchFocused && (

                <kbd className="pointer-events-none absolute right-2 top-1/2 hidden h-5 -translate-y-1/2 select-none items-center gap-0.5 rounded border border-border/60 bg-zinc-100 px-1.5 font-mono text-[9px] font-medium text-zinc-400 dark:bg-zinc-800 sm:flex">

                  <span>⌘</span>K

                </kbd>

              )}

              {showHistory && (

                <SearchHistoryDropdown

                  entries={visibleHistory}

                  onSelect={handleHistorySelect}

                  onRemove={handleHistoryRemove}

                  onClearAll={handleHistoryClear}

                />

              )}

            </form>

          )}

        </div>

      </div>



      <div className="flex items-center gap-1.5">

        <LanguageToggle />

        <ThemeToggle />



        {isAuthenticated && (

          <div className="hidden lg:block ml-1">

            <DropdownMenu>

              <DropdownMenuTrigger asChild>

                <Button

                  variant="ghost"

                  className="h-8 gap-2 px-2 rounded-lg hover:bg-zinc-100 dark:hover:bg-zinc-800/60 text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100"

                >

                  <Avatar className="h-6 w-6 rounded-md border border-border/40 shadow-sm">

                    <AvatarFallback className="rounded-md bg-primary text-primary-foreground font-medium text-[10px]">

                      {user?.username?.[0]?.toUpperCase() ?? "U"}

                    </AvatarFallback>

                  </Avatar>

                  <span className="text-xs font-medium max-w-[80px] truncate">{user?.username}</span>

                  <ChevronDown className="size-3 text-zinc-400" />

                </Button>

              </DropdownMenuTrigger>

              <DropdownMenuContent

                side="bottom"

                className="w-48 rounded-xl p-1.5 shadow-md border border-border/40"

                align="end"

                sideOffset={8}

              >

                <DropdownMenuItem

                  onClick={() => navigate("/stats")}

                  className="rounded-lg py-2 cursor-pointer"

                >

                  <BarChart3 className="mr-2.5 size-4" />

                  <span className="font-medium">{t("nav.stats")}</span>

                </DropdownMenuItem>

                {showCmdFeatures ? (
                  <DropdownMenuItem

                    onClick={() => navigate("/schedules")}

                    className="rounded-lg py-2 cursor-pointer"

                  >

                    <CalendarClock className="mr-2.5 size-4" />

                    <span className="font-medium">{t("nav.schedules")}</span>

                  </DropdownMenuItem>
                ) : null}

                <DropdownMenuItem

                  onClick={() => navigate("/change-password")}

                  className="rounded-lg py-2 cursor-pointer"

                >

                  <KeyRound className="mr-2.5 size-4" />

                  <span className="font-medium">{t("nav.changePassword")}</span>

                </DropdownMenuItem>

                <DropdownMenuSeparator className="my-1" />

                <DropdownMenuItem

                  onClick={handleLogout}

                  className="text-destructive focus:text-destructive focus:bg-destructive/10 rounded-lg py-2 cursor-pointer"

                >

                  <LogOut className="mr-2.5 size-4" />

                  <span className="font-medium">{t("nav.logoutSystem")}</span>

                </DropdownMenuItem>

              </DropdownMenuContent>

            </DropdownMenu>

          </div>

        )}

      </div>



      <CommandMenu open={commandMenuOpen} onOpenChange={setCommandMenuOpen} />

    </header>

  )

}


