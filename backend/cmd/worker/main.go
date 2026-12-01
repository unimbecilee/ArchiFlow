package main

import (
	"log"
	"os"

	"archiflow/backend/internal/config"
	"archiflow/backend/internal/jobqueue"
	"archiflow/backend/internal/jobworker"
	"archiflow/backend/internal/realtime"
	"archiflow/backend/internal/repository"
	"archiflow/backend/internal/services"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func main() {
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://redis:6379/0"
	}

	clamavAddr := os.Getenv("CLAMAV_ADDR")
	if clamavAddr == "" {
		clamavAddr = "clamav:3310"
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatal("config load:", err)
	}

	db, err := config.InitDatabase(cfg.DatabaseURL)
	if err != nil {
		log.Fatal("db init:", err)
	}

	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	minioClient, err := minio.New(cfg.MinioEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.MinioAccessKey, cfg.MinioSecretKey, ""),
		Secure: cfg.MinioUseSSL,
	})
	if err != nil {
		log.Fatal("minio client:", err)
	}

	// Le worker publie aussi des tâches (e-mails des rappels, retrait de l'index).
	if queue, qerr := jobqueue.NewClient(redisURL); qerr != nil {
		log.Printf("job queue unavailable in worker: %v", qerr)
	} else {
		jobqueue.SetGlobalClient(queue)
		defer queue.Close()
	}

	emailService := services.NewEmailService()
	documentRepo := repository.NewDocumentRepository(db)
	folderRepo := repository.NewFolderRepository(db)
	documentService := services.NewDocumentService(documentRepo, folderRepo, cfg.MinioDocumentsBucket)
	searchService := services.NewSearchService(documentRepo)
	documentService.SetSearch(searchService)

	// Moteur de workflow : mêmes dépendances que l'API ; les notifications temps réel passent par Redis.
	userRepo := repository.NewUserRepository(db)
	collabRepo := repository.NewCollaborationRepository(db)
	workflowRepo := repository.NewWorkflowRepository(db)
	rtBroker, closeBroker, brokerErr := realtime.NewBroker(realtime.NewHub(), os.Getenv("REDIS_URL"))
	if brokerErr != nil {
		log.Printf("realtime broker unavailable (in-memory only): %v", brokerErr)
	}
	defer closeBroker()
	notificationService := services.NewNotificationService(collabRepo, emailService, userRepo, services.NewNotificationRealtime(collabRepo, rtBroker))
	workflowService := services.NewWorkflowService(workflowRepo, documentRepo, collabRepo, userRepo, notificationService,
		services.NewWorkflowRealtime(workflowRepo, userRepo, rtBroker))

	automationService := services.NewAutomationService(db, folderRepo, collabRepo, workflowService)

	container := &jobworker.Services{
		DocumentService:      documentService,
		CollaborationService: nil,
		NotificationService:  notificationService,
		WorkflowService:      workflowService,
		UploadService:        nil,
		EmailService:         emailService,
		SearchService:        searchService,
		AutomationService:    automationService,
	}

	worker, err := jobworker.NewWorker(redisURL, container, minioClient, clamavAddr)
	if err != nil {
		log.Fatal("worker init:", err)
	}

	if err := worker.Start(); err != nil {
		log.Fatal("worker run:", err)
	}
}
