package services

import (
	"fmt"

	"archiflow/backend/internal/models"
	"archiflow/backend/internal/repository"
)

const (
	NotifTypeWorkflowPending   = "WORKFLOW_PENDING"
	NotifTypeWorkflowApproved  = "WORKFLOW_APPROVED"
	NotifTypeWorkflowRejected  = "WORKFLOW_REJECTED"
	NotifTypeWorkflowCancelled = "WORKFLOW_CANCELLED"
	NotifTypeWorkflowAdvanced  = "WORKFLOW_STEP"
	NotifTypeWorkflowReturned  = "WORKFLOW_RETURNED"
	NotifTypeWorkflowEscalated = "WORKFLOW_ESCALATED"
	NotifTypeWorkflowDelegated = "WORKFLOW_DELEGATED"
)

type NotificationService struct {
	collab   *repository.CollaborationRepository
	email    *EmailService
	users    repository.UserRepository
	realtime *NotificationRealtime
}

func NewNotificationService(
	collab *repository.CollaborationRepository,
	email *EmailService,
	users repository.UserRepository,
	rt *NotificationRealtime,
) *NotificationService {
	return &NotificationService{collab: collab, email: email, users: users, realtime: rt}
}

func (s *NotificationService) Send(userID uint, typ, title, message, link string) error {
	if userID == 0 {
		return nil
	}
	n := &models.Notification{
		UserID:  userID,
		Type:    typ,
		Title:   title,
		Message: message,
		Link:    link,
	}
	if err := s.collab.CreateNotification(n); err != nil {
		return err
	}
	if s.realtime != nil {
		s.realtime.Publish(userID, *n)
	}
	if s.email != nil && s.email.Enabled() && s.users != nil {
		if u, err := s.users.GetByID(userID); err == nil && u.IsActive && u.Email != "" {
			s.email.SendAsync(u.Email, "ArchiFlow — "+title, notificationBody(u.FirstName, message, link))
		}
	}
	return nil
}

func (s *NotificationService) SendMany(userIDs []uint, typ, title, message, link string) {
	seen := make(map[uint]struct{}, len(userIDs))
	for _, id := range userIDs {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		_ = s.Send(id, typ, title, message, link)
	}
}

func notificationBody(firstName, message, link string) string {
	greeting := "Bonjour,"
	if firstName != "" {
		greeting = "Bonjour " + firstName + ","
	}
	body := greeting + "\n\n" + message + "\n"
	if link != "" {
		body += fmt.Sprintf("\nOuvrir dans ArchiFlow : %s\n", AppURL(link))
	}
	return body + "\n— ArchiFlow"
}
