package main

import (
	"context"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/dbmigrate"
	"archiflow/backend/internal/handlers"
	"archiflow/backend/internal/jobqueue"
	"archiflow/backend/internal/middleware"
	"archiflow/backend/internal/models"
	"archiflow/backend/internal/realtime"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/seed"
	"archiflow/backend/internal/services"
	"archiflow/backend/internal/utils"
	migrations "archiflow/backend/migrations"

	"github.com/labstack/echo/v4"
	echomiddleware "github.com/labstack/echo/v4/middleware"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func main() {
	logger, err := zap.NewProduction()
	if err != nil {
		log.Fatalf("Failed to initialize logger: %v", err)
	}
	defer logger.Sync()

	cfg, err := config.Load()
	if err != nil {
		logger.Fatal("Failed to load configuration", zap.Error(err))
	}
	for _, w := range config.SecurityWarnings() {
		logger.Warn("security warning", zap.String("detail", w))
	}

	db, err := config.InitDatabase(cfg.DatabaseURL)
	if err != nil {
		logger.Fatal("Failed to initialize database", zap.Error(err))
	}

	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		runMigrationsCLI(logger, db, os.Args[2:])
		return
	}

	// GORM crée / aligne le schéma applicatif avant les migrations SQL
	// (ex. 000002 ALTER audit_events nécessite la table).
	if err := db.AutoMigrate(
		&models.User{},
		&models.UserRefreshToken{},
		&models.Folder{},
		&models.Document{},
		&models.DocumentSignature{},
		&models.AutomationRule{},
		&models.DocumentEditSession{},
		&models.DocumentEditParticipant{},
		&models.AutomationRun{},
		&models.Workflow{},
		&models.WorkflowStep{},
		&models.WorkflowApprover{},
		&models.WorkflowInstance{},
		&models.WorkflowApproval{},
		&models.DocumentShare{},
		&models.ExternalShare{},
		&models.ShareAccessLog{},
		&models.FileRequest{},
		&models.FileRequestUpload{},
		&models.WorkflowDelegation{},
		&models.WorkflowEvent{},
		&models.WorkflowConsultation{},
		&models.RetentionPolicy{},
		&models.LegalHold{},
		&models.NotificationPreference{},
		&models.DocumentComment{},
		&models.DocumentVersion{},
		&models.Tag{},
		&models.DocumentTagLink{},
		&models.Notification{},
		&models.DocumentFavorite{},
		&models.SftpIngestEvent{},
		&models.ServiceAccount{},
		&models.AuditEvent{},
		&models.AccessPolicy{},
		&models.UploadSession{},
		&models.UploadPart{},
		&models.PasswordResetToken{},
	); err != nil {
		logger.Fatal("Failed to migrate database", zap.Error(err))
	}
	logger.Info("Database migrated successfully")

	// Empty/NULL = legacy rows (pre-AV). Do not mass-flip active "pending" uploads —
	// assertScanAllowsContent already applies a short grace window for those.
	if res := db.Exec(`UPDATE documents SET scan_status = ? WHERE scan_status IS NULL OR scan_status = ''`,
		models.ScanStatusClean); res.Error != nil {
		logger.Warn("scan_status backfill skipped", zap.Error(res.Error))
	} else if res.RowsAffected > 0 {
		logger.Info("scan_status backfill applied", zap.Int64("rows", res.RowsAffected))
	}

	mgr, mgrErr := dbmigrate.New(db, migrations.All())
	if mgrErr != nil {
		logger.Fatal("Migration manager init failed", zap.Error(mgrErr))
	}
	if dirty, dErr := mgr.ForceCleanDirty(); dErr != nil {
		logger.Fatal("Failed to recover dirty migration state", zap.Error(dErr))
	} else if dirty {
		logger.Warn("Cleared dirty migration flag; re-applying pending SQL migrations")
	}
	if uErr := mgr.Up(); uErr != nil && !errors.Is(uErr, dbmigrate.ErrNoChange) {
		logger.Fatal("SQL migrations failed", zap.Error(uErr))
	} else if errors.Is(uErr, dbmigrate.ErrNoChange) {
		logger.Info("SQL migrations up to date")
	} else {
		logger.Info("SQL migrations applied")
	}

	if cfg.MinioEndpoint != "" {
		_, err = config.InitMinio(cfg.MinioEndpoint, cfg.MinioAccessKey, cfg.MinioSecretKey, cfg.MinioUseSSL)
		if err != nil {
			logger.Warn("Failed to initialize MinIO", zap.Error(err))
		} else {
			if err := config.EnsureBucket(cfg.MinioDocumentsBucket); err != nil {
				logger.Warn("EnsureBucket documents failed", zap.Error(err))
			}
			if err := config.EnsureBucket(cfg.MinioSFTPInboxBucket); err != nil {
				logger.Warn("EnsureBucket sftp inbox failed", zap.Error(err))
			}
			publicEndpoint := os.Getenv("MINIO_PUBLIC_ENDPOINT")
			if publicEndpoint == "" {
				publicEndpoint = cfg.MinioEndpoint
			}
			publicSSL := os.Getenv("MINIO_PUBLIC_USE_SSL") == "true"
			if err := config.InitMinioPublicURL(publicEndpoint, publicSSL, cfg.MinioAccessKey, cfg.MinioSecretKey); err != nil {
				logger.Warn("MinIO public presign client init failed", zap.Error(err))
			}
		}
	}

	jobQueue, err := jobqueue.NewClient(os.Getenv("REDIS_URL"))
	if err != nil {
		logger.Warn("Job queue unavailable, async jobs disabled", zap.Error(err))
	} else {
		logger.Info("Job queue connected")
		jobqueue.SetGlobalClient(jobQueue)
		defer jobQueue.Close()
	}

	redisLimiter, err := middleware.NewRedisRateLimiter(os.Getenv("REDIS_URL"))
	if err != nil {
		logger.Warn("Redis rate limiter unavailable", zap.Error(err))
	} else {
		logger.Info("Redis rate limiter connected")
		defer redisLimiter.Close()
	}

	jwtUtil := utils.NewJWTUtil(cfg.JWTSecret, cfg.JWTRefreshSecret)

	userRepo := repository.NewUserRepository(db)
	refreshTokenRepo := repository.NewRefreshTokenRepository(db)
	folderRepo := repository.NewFolderRepository(db)
	documentRepo := repository.NewDocumentRepository(db)
	uploadRepo := repository.NewUploadRepository(db)
	workflowRepo := repository.NewWorkflowRepository(db)
	collabRepo := repository.NewCollaborationRepository(db)
	favRepo := repository.NewFavoriteRepository(db)

	emailService := services.NewEmailService()
	sftpRepo := repository.NewSftpRepository(db)
	sftpGoAdmin := services.NewSftpGoAdminClient()
	userSftpGoSync := services.NewUserSftpGoSync(sftpGoAdmin, userRepo, sftpRepo)
	auditService := services.NewAuditService(sftpRepo)
	seed.SyncSystemWorkflows(db)
	seed.DefaultAdmin(db)
	seed.BackfillSftpDefaults(db)
	sessionService := services.NewSessionService(userRepo, refreshTokenRepo, jwtUtil)
	authService := services.NewAuthService(userRepo, jwtUtil, sessionService, userSftpGoSync)
	folderService := services.NewFolderService(folderRepo, documentRepo)
	documentService := services.NewDocumentService(documentRepo, folderRepo, cfg.MinioDocumentsBucket)
	retentionService := services.NewRetentionService(db)
	searchService := services.NewSearchService(documentRepo)
	documentService.SetRetention(retentionService)
	documentService.SetSearch(searchService)
	rtHub := realtime.NewHub()
	rtBroker, closeBroker, brokerErr := realtime.NewBroker(rtHub, os.Getenv("REDIS_URL"))
	if brokerErr != nil {
		logger.Warn("Redis realtime unavailable, using in-memory hub only", zap.Error(brokerErr))
	} else if os.Getenv("REDIS_URL") != "" {
		logger.Info("Realtime broker: Redis pub/sub")
	}
	defer closeBroker()
	notificationRealtime := services.NewNotificationRealtime(collabRepo, rtBroker)
	workflowRealtime := services.NewWorkflowRealtime(workflowRepo, userRepo, rtBroker)
	uploadQuotaService := services.NewUploadQuotaService(documentRepo, uploadRepo)
	uploadService := services.NewUploadService(uploadRepo, documentRepo, folderRepo, uploadQuotaService, notificationRealtime, cfg.MinioDocumentsBucket)
	notificationService := services.NewNotificationService(collabRepo, emailService, userRepo, notificationRealtime)
	workflowService := services.NewWorkflowService(workflowRepo, documentRepo, collabRepo, userRepo, notificationService, workflowRealtime)
	signatureService := services.NewSignatureService(db, documentRepo, userRepo, services.NewMFAService())
	workflowService.SetArchiveSealer(func(docID uint) {
		if err := signatureService.SealDocument(context.Background(), docID); err != nil {
			logger.Warn("scellement à l'archivage impossible", zap.Uint("document", docID), zap.Error(err))
		}
	})
	automationService := services.NewAutomationService(db, folderRepo, collabRepo, workflowService)
	delegationService := services.NewWorkflowDelegationService(workflowRepo, userRepo, notificationService, workflowRealtime)
	// Rattrapage au démarrage ; l'automatisation périodique (rappels, escalades) tourne dans le worker.
	if rep := workflowService.RunAutomation(); rep.Repaired+rep.Reminders+rep.Escalations > 0 {
		logger.Info("Workflow automation at startup",
			zap.Int("repaired", rep.Repaired), zap.Int("reminders", rep.Reminders), zap.Int("escalations", rep.Escalations))
	}
	collaborationService := services.NewCollaborationService(collabRepo, documentRepo, userRepo, workflowRepo, cfg.MinioDocumentsBucket, notificationRealtime)
	policyService := services.NewPolicyService(collaborationService, documentRepo, userRepo, sftpRepo)
	versionPublisher := services.NewVersionPublisher(collaborationService, policyService)
	uploadService.SetVersionPublisher(versionPublisher)
	collaborationService.SetNotifier(notificationService)
	officeService := services.NewOfficeService(collaborationService, userRepo, policyService)
	favoriteService := services.NewFavoriteService(favRepo, documentRepo, collaborationService)
	adminService := services.NewAdminService(userRepo, userSftpGoSync, emailService, sessionService, policyService)
	accessPolicyService := services.NewAccessPolicyService(sftpRepo, policyService)
	sftpAuthService := services.NewSftpGoAuthService(userRepo, sftpRepo, auditService)
	sftpIngestService := services.NewSFTPIngestService(
		sftpRepo, documentRepo, userRepo, auditService, notificationRealtime,
		cfg.MinioDocumentsBucket, cfg.MinioSFTPInboxBucket, collaborationService,
	)
	sftpgoUploadClient := services.NewSFTPGoUploadClient()
	uploadTokenService := services.NewUploadTokenService(sftpgoUploadClient, folderService, userRepo, uploadQuotaService)

	editSessionService := services.NewEditSessionService(db, userRepo)
	if vp, ok := versionPublisher.(interface{ SetEditSessions(*services.EditSessionService) }); ok {
		vp.SetEditSessions(editSessionService)
	}
	workflowService.SetEditGuard(func(docID, userID uint) error {
		return editSessionService.Check(context.Background(), docID, userID)
	})
	mfaService := services.NewMFAService()
	shareService := services.NewShareService(
		repository.NewShareRepository(db),
		config.MinioClient,
		cfg.MinioDocumentsBucket,
	)
	shareService.SetEditGuard(editSessionService.Check)
	oidcService, oidcErr := services.NewOIDCService(context.Background())
	if oidcErr != nil {
		logger.Warn("OIDC unavailable", zap.Error(oidcErr))
	}
	scimService := services.NewSCIMService(userRepo)
	authHandler := handlers.NewAuthHandler(authService, auditService)
	shareService.SetNotifier(notificationService)
	shareHandler := handlers.NewShareHandler(shareService, auditService)
	publicLinkHandler := handlers.NewPublicLinkHandler(shareService)
	passwordResetHandler := handlers.NewPasswordResetHandler(
		services.NewPasswordResetService(db, userRepo, emailService, sessionService), auditService)
	mfaHandler := handlers.NewMFAHandler(mfaService, authService)
	oidcHandler := handlers.NewOIDCHandler(oidcService, authService)
	scimHandler := handlers.NewSCIMHandler(scimService)
	folderHandler := handlers.NewFolderHandler(folderService)
	documentHandler := handlers.NewDocumentHandler(documentService, collaborationService, policyService, auditService)
	documentHandler.SetConsultationRecorder(workflowService)
	automationHandler := handlers.NewAutomationHandler(automationService)
	signatureHandler := handlers.NewSignatureHandler(signatureService, policyService, auditService)
	retentionHandler := handlers.NewRetentionHandler(retentionService, documentService, policyService)
	uploadHandler := handlers.NewUploadHandler(uploadService)
	uploadTokenHandler := handlers.NewUploadTokenHandler(uploadTokenService)
	collaborationHandler := handlers.NewCollaborationHandler(collaborationService, auditService, policyService)
	favoriteHandler := handlers.NewFavoriteHandler(favoriteService, documentHandler)
	adminHandler := handlers.NewAdminHandler(adminService, auditService)
	accessPolicyHandler := handlers.NewAccessPolicyHandler(accessPolicyService, auditService)
	sftpGoHandler := handlers.NewSftpGoHandler(sftpAuthService, sftpIngestService, auditService)
	workflowHandler := handlers.NewWorkflowHandler(workflowService, delegationService, auditService)
	workflowHandler.SetPolicy(policyService)
	adminWorkflowHandler := handlers.NewAdminWorkflowHandler(workflowService)
	officeService.SetEditSessions(editSessionService)
	editSessionHandler := handlers.NewEditSessionHandler(editSessionService)
	editLock := handlers.EditLockGuard(editSessionService)
	officeHandler := handlers.NewOfficeHandler(officeService, auditService)
	dashboardHandler := handlers.NewDashboardHandler(documentRepo, collabRepo, favRepo, workflowService)
	healthHandler := handlers.NewHealthHandler(db, cfg.MinioDocumentsBucket)
	wsHandler := handlers.NewWSHandler(rtHub, jwtUtil, sessionService)

	e := echo.New()
	e.Validator = handlers.NewEchoValidator()
	e.Use(middleware.RequestID())
	e.Use(middleware.RequestTimer())
	e.Use(middleware.Logger(logger))
	e.Use(middleware.SecurityHeaders())
	e.Use(middleware.CORS())
	e.Use(echomiddleware.Recover())

	api := e.Group("/api")
	api.GET("/auth/config", authHandler.PublicConfig)

	authPublic := api.Group("/auth")
	authPublic.Use(middleware.AuthRateLimit())
	if redisLimiter != nil {
		authPublic.Use(redisLimiter.Middleware(middleware.RedisRateLimitConfig{
			KeyPrefix: "auth",
			Rate:      10,
			Burst:     20,
			KeyFunc:   func(c echo.Context) string { return c.RealIP() },
		}))
	}
	authPublic.POST("/register", authHandler.Register)
	authPublic.POST("/login", authHandler.Login)
	authPublic.POST("/verify-mfa", authHandler.VerifyMFA)
	authPublic.POST("/forgot-password", passwordResetHandler.Forgot)
	authPublic.POST("/reset-password", passwordResetHandler.Reset)

	// Liens publics (sans compte) : partage externe et dépôt de fichiers.
	linkOpen := middleware.PublicLinkRateLimit(10, 10)
	linkUse := middleware.PublicLinkRateLimit(120, 60)
	public := api.Group("/public")
	public.POST("/shares/:token/open", publicLinkHandler.OpenShare, linkOpen)
	public.GET("/shares/:token/preview", publicLinkHandler.PreviewShare, linkUse)
	public.GET("/shares/:token/download", publicLinkHandler.DownloadShare, linkUse)
	public.POST("/file-requests/:token/open", publicLinkHandler.OpenDeposit, linkOpen)
	public.POST("/file-requests/:token/uploads", publicLinkHandler.PrepareDeposit, linkUse)
	public.POST("/file-requests/:token/uploads/complete", publicLinkHandler.CompleteDeposit, linkUse)
	// OIDC SSO
	api.GET("/auth/oidc/login", oidcHandler.Login)
	api.GET("/auth/oidc/callback", oidcHandler.Callback)
	// SCIM provisioning
	scim := e.Group("/scim/v2", middleware.SCIMAuth())
	scim.GET("/Users", scimHandler.ListUsers)
	scim.POST("/Users", scimHandler.CreateUser)
	scim.GET("/Users/:id", scimHandler.GetUser)
	scim.PUT("/Users/:id", scimHandler.UpdateUser)
	scim.PATCH("/Users/:id", scimHandler.UpdateUser)
	scim.DELETE("/Users/:id", scimHandler.DeleteUser)
	// Public share access (no JWT)
	e.GET("/s/:token", shareHandler.AccessShare)
	e.GET("/s/:token/download", shareHandler.DownloadShare)
	e.GET("/s/:token/preview", shareHandler.PreviewShare)
	e.POST("/s/file-request/upload", shareHandler.UploadFileRequestMultipart)
	// Refresh/logout : appelés à chaque chargement de page et protégés par un cookie
	// non devinable ; ils ne partagent pas le plafond anti force brute du login.
	authSession := middleware.SessionRateLimit()
	api.POST("/auth/refresh", authHandler.RefreshToken, authSession)
	api.POST("/auth/logout", authHandler.ClearSession, authSession)

	// WebSocket : ticket court dans ws_handler (POST /api/ws/ticket pour obtenir le ticket)
	api.GET("/ws", wsHandler.Connect)

	// OnlyOffice Document Server (auth par token HMAC, pas JWT utilisateur)
	api.GET("/office/files/:id/:token", officeHandler.DownloadFile, middleware.OnlyOfficeCircuitBreaker())
	api.POST("/office/callback/:id/:token", officeHandler.Callback, middleware.OnlyOfficeCircuitBreaker())
	api.GET("/wopi/files/:id", officeHandler.WopiCheckFileInfo, middleware.CollaboraCircuitBreaker())
	api.GET("/wopi/files/:id/contents", officeHandler.WopiGetFile, middleware.CollaboraCircuitBreaker())
	api.GET("/wopi/versions/:vid", officeHandler.WopiVersionCheckFileInfo, middleware.CollaboraCircuitBreaker())
	api.GET("/wopi/versions/:vid/contents", officeHandler.WopiVersionGetFile, middleware.CollaboraCircuitBreaker())
	api.POST("/wopi/files/:id/contents", officeHandler.WopiPutFile, middleware.CollaboraCircuitBreaker())

	// SFTPGo MFT — external auth + webhooks (pas de JWT utilisateur).
	// /auth exige le même secret que /hooks (header X-SFTPGO-Secret) — voir SFTPGO_HTTP__HEADERS.
	sftpgoAPI := api.Group("/integrations/sftpgo")
	sftpgoAPI.POST("/auth", sftpGoHandler.Auth, middleware.SftpGoWebhookAuth(), middleware.AuthRateLimit())
	sftpgoAPI.POST("/hooks", sftpGoHandler.Hooks, middleware.SftpGoWebhookAuth())

	protected := api.Group("")
	protected.Use(middleware.JWTAuth(jwtUtil, sessionService))
	protected.Use(middleware.ProtectedRateLimit())
	if redisLimiter != nil {
		protected.Use(redisLimiter.Middleware(middleware.RedisRateLimitConfig{
			KeyPrefix: "api",
			Rate:      100,
			Burst:     200,
			KeyFunc: func(c echo.Context) string {
				if uid, ok := c.Get("userID").(uint); ok && uid > 0 {
					return strconv.FormatUint(uint64(uid), 10)
				}
				return c.RealIP()
			},
		}))
	}
	protected.Use(middleware.MustChangePassword(userRepo))
	protected.POST("/auth/logout", authHandler.Logout)
	protected.GET("/auth/me", authHandler.GetMe)
	protected.PUT("/auth/me", authHandler.UpdateProfile)
	protected.PUT("/auth/change-password", authHandler.ChangePassword)

	// MFA endpoints (protected)
	mfaProtected := protected.Group("/mfa")
	mfaProtected.POST("/enroll", mfaHandler.InitiateEnrollment)
	mfaProtected.POST("/confirm", mfaHandler.ConfirmEnrollment)
	mfaProtected.POST("/disable", mfaHandler.DisableMFA)
	mfaProtected.GET("/status", mfaHandler.GetMFAStatus)
	mfaProtected.POST("/recovery-codes", mfaHandler.RegenerateRecoveryCodes)

	// GED — dossiers & documents
	protected.GET("/folders", folderHandler.List)
	protected.GET("/folders/flat", folderHandler.ListFlat)
	protected.POST("/folders", folderHandler.Create)
	protected.GET("/folders/:id/breadcrumb", folderHandler.Breadcrumb)
	protected.GET("/folders/:id", folderHandler.Get)
	protected.PUT("/folders/:id", folderHandler.Update)
	protected.DELETE("/folders/:id", folderHandler.Delete)

	protected.GET("/dashboard/stats", dashboardHandler.Stats)

	protected.GET("/documents/my", documentHandler.ListMy)
	searchMWs := []echo.MiddlewareFunc{middleware.APIRateLimit()}
	if redisLimiter != nil {
		searchMWs = append(searchMWs, redisLimiter.Middleware(middleware.RedisRateLimitConfig{
			KeyPrefix: "search",
			Rate:      30,
			Burst:     60,
			KeyFunc: func(c echo.Context) string {
				if uid, ok := c.Get("userID").(uint); ok && uid > 0 {
					return strconv.FormatUint(uint64(uid), 10)
				}
				return c.RealIP()
			},
		}))
	}
	protected.GET("/documents/search", documentHandler.Search, searchMWs...)
	protected.GET("/documents/recent", documentHandler.ListRecent)
	protected.GET("/documents/trash", documentHandler.ListTrash)
	protected.POST("/documents/upload", documentHandler.Upload, middleware.UploadRateLimit())
	protected.POST("/shares", shareHandler.CreateShare)
	protected.GET("/shares", shareHandler.ListShares)
	protected.DELETE("/shares/:id", shareHandler.RevokeShare)
	protected.POST("/file-requests", shareHandler.CreateFileRequest)
	protected.GET("/file-requests", shareHandler.ListFileRequests)
	protected.GET("/file-requests/:id/uploads", shareHandler.FileRequestUploads)
	protected.DELETE("/file-requests/:id", shareHandler.CloseFileRequest)

	protected.POST("/upload/sessions", uploadHandler.InitSession, middleware.UploadInitRateLimit())
	mpuControl := middleware.UploadMPUControlRateLimit()
	protected.GET("/upload/sessions/:id", uploadHandler.GetStatus, mpuControl)
	protected.GET("/upload/sessions/:id/parts/:n/url", uploadHandler.PresignPart, mpuControl)
	protected.POST("/upload/sessions/:id/complete", uploadHandler.Complete, mpuControl, middleware.Idempotency(db))
	protected.DELETE("/upload/sessions/:id", uploadHandler.Abort, mpuControl)

	protected.POST("/upload/token", uploadTokenHandler.MintToken, middleware.SftpGoJWTMintRateLimit())
	protected.POST("/upload/token/refresh", uploadTokenHandler.RefreshToken, middleware.SftpGoJWTMintRateLimit())

	protected.POST("/documents/:id/restore", documentHandler.Restore, editLock)
	protected.DELETE("/documents/:id/purge", documentHandler.Purge, editLock)
	protected.GET("/documents/:id/hold", retentionHandler.Status)
	protected.POST("/documents/:id/hold", retentionHandler.Hold)
	protected.POST("/documents/:id/hold/:holdId/release", retentionHandler.Release)
	protected.GET("/documents/:id/signatures", signatureHandler.List)
	protected.POST("/documents/:id/signatures", signatureHandler.Sign, editLock, middleware.ReauthRateLimit(10, 5))
	protected.POST("/documents/:id/lock", documentHandler.Lock, editLock)
	protected.DELETE("/documents/:id/lock", documentHandler.Unlock, editLock)
	protected.GET("/documents/:id/favorite", favoriteHandler.Status)
	protected.POST("/documents/:id/favorite", favoriteHandler.Add)
	protected.DELETE("/documents/:id/favorite", favoriteHandler.Remove)
	protected.GET("/documents/:id/content", collaborationHandler.GetDocumentContent, editLock)
	protected.GET("/documents/:id/office/config", officeHandler.EditorConfig)
	protected.GET("/documents/:id/edit-session", editSessionHandler.Status)
	protected.POST("/documents/:id/edit-session/heartbeat", editSessionHandler.Heartbeat)
	protected.POST("/documents/:id/edit-session/leave", editSessionHandler.Leave)
	protected.GET("/documents/:id", documentHandler.Get)
	protected.PATCH("/documents/:id", documentHandler.Patch, editLock)
	protected.GET("/documents/:id/download", documentHandler.Download, editLock)
	protected.GET("/documents/:id/download-url", documentHandler.DownloadURL, editLock)
	protected.GET("/documents/:id/preview", documentHandler.Preview, editLock)
	protected.DELETE("/documents/:id", documentHandler.Delete, editLock)

	protected.GET("/workflows", workflowHandler.ListWorkflows)
	protected.POST("/workflows/:id/start", workflowHandler.Start)
	protected.POST("/workflows/validation/start", workflowHandler.StartValidation)
	protected.POST("/workflows/validation/restart", workflowHandler.RestartValidation)
	protected.GET("/documents/:id/validation-context", workflowHandler.ValidationContext)
	protected.GET("/workflows/history", workflowHandler.History)
	protected.GET("/workflows/history/export", workflowHandler.HistoryExport)
	protected.GET("/documents/:id/workflow-history", workflowHandler.DocumentHistory)
	protected.GET("/workflows/instances/pending", workflowHandler.Pending)
	protected.GET("/workflows/instances/in-progress", workflowHandler.InProgress)
	protected.GET("/workflows/instances/completed", workflowHandler.Completed)
	protected.GET("/workflows/instances/my-decisions", workflowHandler.MyDecisions)
	protected.GET("/workflows/instances/:id", workflowHandler.GetInstance)
	protected.POST("/workflows/instances/:id/approve", workflowHandler.Approve, middleware.Idempotency(db))
	protected.POST("/workflows/instances/:id/reject", workflowHandler.Reject, middleware.Idempotency(db))
	protected.POST("/workflows/instances/:id/return", workflowHandler.Return, middleware.Idempotency(db))
	protected.POST("/workflows/instances/:id/resubmit", workflowHandler.Resubmit)
	protected.POST("/workflows/instances/:id/cancel", workflowHandler.Cancel)
	protected.GET("/workflows/route", workflowHandler.Route)
	protected.GET("/workflows/delegates", workflowHandler.ListDelegates)
	protected.GET("/workflows/delegations", workflowHandler.ListDelegations)
	protected.POST("/workflows/delegations", workflowHandler.CreateDelegation)
	protected.DELETE("/workflows/delegations/:id", workflowHandler.RevokeDelegation)

	protected.GET("/documents/shared-with-me", collaborationHandler.SharedWithMe)
	protected.POST("/documents/:id/share", collaborationHandler.Share, editLock, middleware.Idempotency(db))
	protected.GET("/documents/:id/comments", collaborationHandler.ListComments)
	protected.POST("/documents/:id/comments", collaborationHandler.AddComment)
	protected.DELETE("/documents/:id/comments/:commentId", collaborationHandler.DeleteComment)
	protected.GET("/documents/:id/versions/:versionId/download", collaborationHandler.DownloadVersion, editLock)
	protected.GET("/documents/:id/versions/:versionId/preview", collaborationHandler.PreviewVersion, editLock)
	protected.POST("/documents/:id/versions/:versionId/restore", collaborationHandler.RestoreVersion, editLock)
	protected.GET("/documents/:id/versions", collaborationHandler.ListVersions)
	protected.POST("/documents/:id/versions", collaborationHandler.UploadVersion, editLock)
	protected.POST("/documents/:id/versions/edit", collaborationHandler.SaveDocumentEdit, editLock)
	protected.GET("/documents/:id/tags", collaborationHandler.GetDocumentTags)
	protected.POST("/documents/:id/tags", collaborationHandler.AddDocumentTag)
	protected.DELETE("/documents/:id/tags/:tagId", collaborationHandler.RemoveDocumentTag)
	protected.GET("/tags", collaborationHandler.ListTags)
	protected.GET("/notifications", collaborationHandler.ListNotifications)
	protected.GET("/notifications/stream", collaborationHandler.StreamNotifications)
	protected.PUT("/notifications/:id/read", collaborationHandler.MarkNotificationRead)
	protected.PUT("/notifications/read-all", collaborationHandler.MarkAllRead)

	protected.GET("/favorites", favoriteHandler.List)

	protected.POST("/ws/ticket", wsHandler.IssueTicket)

	admin := protected.Group("/admin", middleware.RequireAdmin())
	admin.GET("/users", adminHandler.ListUsers)
	admin.POST("/users", adminHandler.CreateUser)
	admin.GET("/users/:id", adminHandler.GetUser)
	admin.PUT("/users/:id", adminHandler.PutUser)
	admin.PATCH("/users/:id", adminHandler.PatchUser)
	admin.POST("/users/:id/resend-credentials", adminHandler.ResendCredentials)
	admin.POST("/users/:id/service-accounts", adminHandler.CreateServiceAccount)
	admin.GET("/users/:id/service-accounts", adminHandler.ListServiceAccounts)
	admin.DELETE("/users/:id", adminHandler.DeleteUser)

	admin.GET("/automation-rules", automationHandler.List)
	admin.POST("/automation-rules", automationHandler.Create)
	admin.PUT("/automation-rules/:id", automationHandler.Update)
	admin.DELETE("/automation-rules/:id", automationHandler.Delete)
	admin.GET("/automation-rules/:id/runs", automationHandler.Runs)
	admin.GET("/audit/verify", adminHandler.AuditVerify)
	admin.GET("/feature-flags", adminHandler.FeatureFlags)

	admin.GET("/workflows", adminWorkflowHandler.List)
	admin.GET("/workflows/:id", adminWorkflowHandler.Get)
	admin.POST("/workflows", adminWorkflowHandler.Create)
	admin.PUT("/workflows/:id", adminWorkflowHandler.Put)
	admin.DELETE("/workflows/:id", adminWorkflowHandler.Delete)

	admin.GET("/retention-policies", retentionHandler.ListPolicies)
	admin.POST("/retention-policies", retentionHandler.CreatePolicy)

	admin.GET("/access-policies", accessPolicyHandler.List)
	admin.POST("/access-policies", accessPolicyHandler.Create)
	admin.PUT("/access-policies/:id", accessPolicyHandler.Update)
	admin.DELETE("/access-policies/:id", accessPolicyHandler.Delete)

	e.GET("/health", healthHandler.Liveness)
	e.GET("/readyz", healthHandler.Ready)

	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			if n := shareService.CleanupAbandonedDeposits(context.Background()); n > 0 {
				logger.Info("removed abandoned deposits", zap.Int("count", n))
			}
			if n, err := uploadService.CleanupExpired(context.Background()); err != nil {
				logger.Warn("upload cleanup failed", zap.Error(err))
			} else if n > 0 {
				logger.Info("aborted expired upload sessions", zap.Int("count", n))
			}
			if res, err := auditService.VerifyChain(context.Background()); err != nil {
				logger.Warn("audit chain verification failed", zap.Error(err))
			} else if res.Mismatches > 0 {
				logger.Error("audit chain mismatch", zap.Int("checked", res.Checked), zap.Int("mismatches", res.Mismatches), zap.Uint("first_bad_id", res.FirstBadID))
			} else {
				logger.Info("audit chain verified", zap.Int("checked", res.Checked))
			}
		}
	}()

	logger.Info("Starting server", zap.String("port", cfg.ServerPort))
	if err := e.Start(":" + cfg.ServerPort); err != nil {
		logger.Fatal("Server failed to start", zap.Error(err))
	}
}

func runMigrationsCLI(logger *zap.Logger, db *gorm.DB, args []string) {
	mgr, err := dbmigrate.New(db, migrations.All())
	if err != nil {
		logger.Fatal("Migration manager init failed", zap.Error(err))
	}
	cmd := "up"
	if len(args) > 0 {
		cmd = strings.ToLower(args[0])
	}
	switch cmd {
	case "up":
		err = mgr.Up()
	case "down":
		if len(args) < 2 {
			logger.Fatal("usage: migrate down <steps>")
		}
		n, convErr := strconv.Atoi(args[1])
		if convErr != nil || n <= 0 {
			logger.Fatal("usage: migrate down <steps>", zap.String("steps", args[1]))
		}
		err = mgr.Down(n)
	case "version":
		v, dirty, vErr := mgr.Version()
		if vErr != nil {
			logger.Fatal("Failed to read schema version", zap.Error(vErr))
		}
		logger.Info("schema version", zap.Uint("version", v), zap.Bool("dirty", dirty))
		return
	default:
		logger.Fatal("unknown migrate command", zap.String("command", cmd))
	}
	if err != nil && !errors.Is(err, dbmigrate.ErrNoChange) {
		logger.Fatal("Migration failed", zap.Error(err))
	}
	logger.Info("Migrations done", zap.String("command", cmd))
}
