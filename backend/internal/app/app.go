package app

import (
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"lsdb-go/backend/internal/config"
	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/handler"
	"lsdb-go/backend/internal/middleware"
	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/service"
)

type Server struct {
	DB        *gorm.DB
	Router    *gin.Engine
	cfg       config.Config
	schedules *service.ScheduleService
}

func New() (*Server, error) {
	start := time.Now()
	cfg := config.Load()
	t := time.Now()
	db, err := database.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	log.Printf("db open: %s", time.Since(t))
	t = time.Now()
	if err := database.Migrate(db); err != nil {
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			sqlDB.Close()
		}
		return nil, err
	}
	log.Printf("db migrate: %s", time.Since(t))

	userRepo := repository.NewUserRepository(db)
	itemRepo := repository.NewItemRepository(db)
	roleRepo := repository.NewRoleRepository(db)
	favoriteRepo := repository.NewFavoriteRepository(db)
	settingRepo := repository.NewSettingRepository(db)
	visitStatRepo := repository.NewVisitStatRepository(db)

	authSvc := service.NewAuthService(userRepo, cfg.JWTSecret, cfg.JWTExpireDays, cfg.JWTRefreshDays)
	commandSvc := service.NewCommandService(cfg.FileRoot, cfg.CmdScriptDir)
	scheduleRepo := repository.NewCmdScheduleRepository(db)
	scheduleSvc := service.NewScheduleService(scheduleRepo, commandSvc)
	if err := scheduleSvc.Start(); err != nil {
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			sqlDB.Close()
		}
		return nil, err
	}
	monitorSvc := service.NewMonitorService(cfg.MonitorIdleTimeout)
	resourceSvc := service.NewResourceService(cfg.FileRoot)
	roleSvc := service.NewRoleService(roleRepo, resourceSvc)
	configSvc := service.NewConfigService(settingRepo, cfg)
	itemMatchSvc := service.NewItemMatchService(repository.NewItemMatchRepository(db), configSvc, commandSvc)
	itemReferenceSvc := service.NewItemReferenceService(repository.NewItemReferenceRepository(db))
	matchedVideoSvc := service.NewMatchedVideoService(itemRepo, configSvc)
	systemPlayerSvc := service.NewSystemPlayerService(itemRepo, resourceSvc, matchedVideoSvc, commandSvc)
	itemSvc := service.NewItemService(itemRepo, roleSvc, resourceSvc, matchedVideoSvc)
	favoriteSvc := service.NewFavoriteService(favoriteRepo)
	transferSvc := service.NewTransferService(cfg.TransferTmpDir)
	statsSvc := service.NewStatsService(visitStatRepo)

	authHandler := handler.NewAuthHandler(authSvc)
	commandHandler := handler.NewCommandHandler(commandSvc)
	scheduleHandler := handler.NewScheduleHandler(scheduleSvc)
	monitorHandler := handler.NewMonitorHandler(monitorSvc)
	itemHandler := handler.NewItemHandler(itemSvc, favoriteSvc, statsSvc)
	roleHandler := handler.NewRoleHandler(roleSvc)
	resourceHandler := handler.NewResourceHandler(resourceSvc)
	matchedVideoHandler := handler.NewMatchedVideoHandler(matchedVideoSvc)
	systemPlayerHandler := handler.NewSystemPlayerHandler(systemPlayerSvc)
	speedTestHandler := handler.NewSpeedTestHandler()
	transferHandler := handler.NewTransferHandler(transferSvc)
	configHandler := handler.NewConfigHandler(configSvc)
	itemMatchHandler := handler.NewItemMatchHandler(itemMatchSvc)
	itemReferenceHandler := handler.NewItemReferenceHandler(itemReferenceSvc)
	statsHandler := handler.NewStatsHandler(statsSvc)

	if mode := strings.TrimSpace(cfg.GinMode); mode != "" {
		gin.SetMode(mode)
	}
	r := gin.Default()
	if len(cfg.CORSOrigins) > 0 {
		r.Use(middleware.CORS(cfg.CORSOrigins))
	}
	// Compress JSON/static responses; skip raw file bytes, throughput-test
	// payloads, and the SSE stream (which must not be buffered).
	r.Use(gzip.Gzip(gzip.DefaultCompression, gzip.WithExcludedPaths([]string{
		"/api/resource",
		"/api/matched-video",
		"/api/speedtest",
		"/api/pc/stream",
		"/api/cmd/",
		"/api/transfer",
	})))
	r.POST("/api/auth/register", authHandler.Register)
	r.POST("/api/auth/login", authHandler.Login)
	r.GET("/api/resource", resourceHandler.Get)
	r.GET("/api/matched-video", middleware.AuthHeaderOrQueryRequired(authSvc), matchedVideoHandler.Get)
	// Resource base/type lists are server-owned config, not sensitive; public so
	// the frontend can prime its cache without a token (like /api/resource).
	r.GET("/api/config", configHandler.Get)
	// Device-to-device transfer auth follows LSDB_CMD_SKIP_AUTH, mirroring the
	// command/speedtest routes below. When skip is on, routes stay open but still
	// honor a token via AuthOptional so a signed-in user shows their name; when
	// off, they require auth — the two header-less GETs (EventSource stream /
	// download anchor) accept the token via ?token=, the rest via the header.
	if cfg.CmdSkipAuth {
		r.GET("/api/transfer/stream", middleware.AuthOptional(authSvc), transferHandler.Stream)
		r.GET("/api/transfer/file/:id", middleware.AuthOptional(authSvc), transferHandler.Download)
		r.POST("/api/transfer/text", middleware.AuthOptional(authSvc), transferHandler.SendText)
		r.POST("/api/transfer/file", middleware.AuthOptional(authSvc), transferHandler.Upload)
		r.POST("/api/transfer/rename", middleware.AuthOptional(authSvc), transferHandler.Rename)
		r.DELETE("/api/transfer/file/:id", middleware.AuthOptional(authSvc), transferHandler.Delete)
	} else {
		r.GET("/api/transfer/stream", middleware.AuthHeaderOrQueryRequired(authSvc), transferHandler.Stream)
		r.GET("/api/transfer/file/:id", middleware.AuthHeaderOrQueryRequired(authSvc), transferHandler.Download)
		r.POST("/api/transfer/text", middleware.AuthRequired(authSvc), transferHandler.SendText)
		r.POST("/api/transfer/file", middleware.AuthRequired(authSvc), transferHandler.Upload)
		r.POST("/api/transfer/rename", middleware.AuthRequired(authSvc), transferHandler.Rename)
		r.DELETE("/api/transfer/file/:id", middleware.AuthRequired(authSvc), transferHandler.Delete)
	}
	if cfg.CmdSkipAuth {
		// Static /schedules routes must be registered before /:name wildcards.
		r.GET("/api/cmd/schedules", scheduleHandler.List)
		r.POST("/api/cmd/schedules", scheduleHandler.Create)
		r.PUT("/api/cmd/schedules/:id", scheduleHandler.Update)
		r.DELETE("/api/cmd/schedules/:id", scheduleHandler.Delete)
		r.POST("/api/cmd/schedules/:id/run", scheduleHandler.RunNow)
		r.GET("/api/cmd/schedules/:id/result", scheduleHandler.Result)
		r.POST("/api/cmd/:name/start", commandHandler.Start)
		r.POST("/api/cmd/:name/cancel", commandHandler.Cancel)
		r.GET("/api/cmd/:name/stream", commandHandler.Stream)
		r.POST("/api/cmd/:name", commandHandler.Run)
		r.GET("/api/pc", monitorHandler.GetPC)
		r.GET("/api/pc/stream", monitorHandler.StreamPC)
		r.GET("/api/speedtest/ping", speedTestHandler.Ping)
		r.GET("/api/speedtest/download", speedTestHandler.Download)
		r.POST("/api/speedtest/upload", speedTestHandler.Upload)
	} else {
		r.GET("/api/pc/stream", middleware.AuthHeaderOrQueryRequired(authSvc), monitorHandler.StreamPC)
		r.GET("/api/cmd/:name/stream", middleware.AuthHeaderOrQueryRequired(authSvc), commandHandler.Stream)
	}

	api := r.Group("/api")
	api.Use(middleware.AuthRequired(authSvc))
	api.GET("/system-player/availability", systemPlayerHandler.Availability)
	api.POST("/items/:id/system-play", systemPlayerHandler.Play)
	api.GET("/auth/current", authHandler.Current)
	api.GET("/settings/items-match", configHandler.GetItemsMatch)
	api.PUT("/settings/items-match", configHandler.SaveItemsMatch)
	api.GET("/items-match", itemMatchHandler.List)
	api.POST("/items-match/scan", itemMatchHandler.Scan)
	api.POST("/items-match/folder-stats", itemMatchHandler.FolderStats)
	api.POST("/items-match/import", itemMatchHandler.Import)
	api.POST("/items-match/open-folder", itemMatchHandler.OpenFolder)
	api.POST("/items-match/batch-delete", itemMatchHandler.DeleteBatch)
	api.PUT("/items-match/:id", itemMatchHandler.Update)
	api.DELETE("/items-match/:id", itemMatchHandler.Delete)
	api.GET("/items-reference", itemReferenceHandler.List)
	api.POST("/items-reference", itemReferenceHandler.Create)
	api.POST("/items-reference/batch-delete", itemReferenceHandler.DeleteBatch)
	api.PUT("/items-reference/:itemId", itemReferenceHandler.Update)
	api.DELETE("/items-reference/:itemId", itemReferenceHandler.Delete)
	api.POST("/auth/logout", authHandler.Logout)
	api.POST("/auth/password", authHandler.ChangePassword)
	if !cfg.CmdSkipAuth {
		api.GET("/cmd/schedules", scheduleHandler.List)
		api.POST("/cmd/schedules", scheduleHandler.Create)
		api.PUT("/cmd/schedules/:id", scheduleHandler.Update)
		api.DELETE("/cmd/schedules/:id", scheduleHandler.Delete)
		api.POST("/cmd/schedules/:id/run", scheduleHandler.RunNow)
		api.GET("/cmd/schedules/:id/result", scheduleHandler.Result)
		api.POST("/cmd/:name/start", commandHandler.Start)
		api.POST("/cmd/:name/cancel", commandHandler.Cancel)
		api.POST("/cmd/:name", commandHandler.Run)
		api.GET("/pc", monitorHandler.GetPC)
	}
	api.POST("/resource", resourceHandler.Upload)
	api.DELETE("/resource", resourceHandler.Delete)
	if !cfg.CmdSkipAuth {
		api.GET("/speedtest/ping", speedTestHandler.Ping)
		api.GET("/speedtest/download", speedTestHandler.Download)
		api.POST("/speedtest/upload", speedTestHandler.Upload)
	}
	api.GET("/items", itemHandler.List)
	api.GET("/items/:id", itemHandler.Get)
	api.POST("/items", itemHandler.Create)
	api.PUT("/items/:id", itemHandler.Update)
	api.DELETE("/items/:id", itemHandler.Delete)
	api.GET("/favorites", itemHandler.Favorites)
	api.POST("/items/:id/favorite", itemHandler.AddFavorite)
	api.DELETE("/items/:id/favorite", itemHandler.RemoveFavorite)
	api.GET("/role/:roleId", roleHandler.Get)
	api.GET("/stats/visits", statsHandler.ListVisits)
	api.GET("/stats/logs", statsHandler.ListLogs)
	api.DELETE("/stats/visits", statsHandler.ClearVisits)

	registerFrontend(r, cfg.FrontendDist)

	log.Printf("app initialized in %s", time.Since(start))
	return &Server{DB: db, Router: r, cfg: cfg, schedules: scheduleSvc}, nil
}

func (s *Server) Run() error {
	for _, line := range listenAddressDiagnostics(s.cfg.Addr, localIPv4Addrs) {
		log.Print(line)
	}
	listener, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	return s.serve(listener)
}

func (s *Server) serve(listener net.Listener) error {
	defer listener.Close()
	if s.schedules != nil {
		defer s.schedules.Stop()
	}
	server := &http.Server{Handler: s.Router}
	defer server.Close()
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	if s.schedules != nil {
		if err := s.schedules.RunStartupTasks(); err != nil {
			server.Close()
			<-serveErr
			return err
		}
	}
	return <-serveErr
}

func registerFrontend(r *gin.Engine, dist string) {
	dist = strings.TrimSpace(dist)
	if dist == "" {
		return
	}
	distAbs, err := filepath.Abs(dist)
	if err != nil {
		return
	}
	info, err := os.Stat(distAbs)
	if err != nil || !info.IsDir() {
		return
	}
	indexPath := filepath.Join(distAbs, "index.html")
	if info, err := os.Stat(indexPath); err != nil || info.IsDir() {
		return
	}

	r.NoRoute(func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		if requestPath == "/api" || strings.HasPrefix(requestPath, "/api/") {
			c.Status(http.StatusNotFound)
			return
		}

		if path, ok := frontendFilePath(distAbs, requestPath); ok {
			http.ServeFile(c.Writer, c.Request, path)
			return
		}
		if filepath.Ext(requestPath) != "" {
			c.Status(http.StatusNotFound)
			return
		}
		http.ServeFile(c.Writer, c.Request, indexPath)
	})
}

func frontendFilePath(distAbs, requestPath string) (string, bool) {
	rel := strings.TrimPrefix(requestPath, "/")
	rel = filepath.Clean(filepath.FromSlash(rel))
	if rel == "." {
		return "", false
	}
	if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", false
	}
	path := filepath.Join(distAbs, rel)
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	within, err := filepath.Rel(distAbs, pathAbs)
	if err != nil || strings.HasPrefix(within, "..") || filepath.IsAbs(within) {
		return "", false
	}
	info, err := os.Stat(pathAbs)
	if err != nil || info.IsDir() {
		return "", false
	}
	return pathAbs, true
}
