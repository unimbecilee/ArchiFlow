package services

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"archiflow/backend/internal/repository"
)

// UploadQuotaService enforces storage and concurrent upload limits.
type UploadQuotaService struct {
	docRepo    *repository.DocumentRepository
	uploadRepo *repository.UploadRepository
}

func NewUploadQuotaService(
	docRepo *repository.DocumentRepository,
	uploadRepo *repository.UploadRepository,
) *UploadQuotaService {
	return &UploadQuotaService{
		docRepo:    docRepo,
		uploadRepo: uploadRepo,
	}
}

func maxStorageBytesPerUser() int64 {
	if raw := strings.TrimSpace(os.Getenv("MAX_STORAGE_BYTES")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 500 * (1 << 30) // 500 GiB default
}

func maxConcurrentUploads() int64 {
	if raw := strings.TrimSpace(os.Getenv("MAX_CONCURRENT_UPLOADS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return int64(n)
		}
	}
	return 10
}

// CheckStorage verifies the user can store additional bytes (documents + reserved uploads).
func (q *UploadQuotaService) CheckStorage(ctx context.Context, userID uint, additionalBytes int64) error {
	if userID == 0 || additionalBytes <= 0 {
		return nil
	}
	used, err := q.docRepo.SumSizeByOwner(userID)
	if err != nil {
		return err
	}
	pending, err := q.uploadRepo.SumActiveBytesByUser(userID)
	if err != nil {
		return err
	}
	max := maxStorageBytesPerUser()
	if used+pending+additionalBytes > max {
		return fmt.Errorf("quota stockage depasse (max %d Go)", max/(1<<30))
	}
	return nil
}

// CheckConcurrent verifies active upload session count.
func (q *UploadQuotaService) CheckConcurrent(ctx context.Context, userID uint) error {
	n, err := q.uploadRepo.CountActiveByUser(userID)
	if err != nil {
		return err
	}
	if n >= maxConcurrentUploads() {
		return fmt.Errorf("trop d'uploads simultanes (max %d)", maxConcurrentUploads())
	}
	return nil
}
