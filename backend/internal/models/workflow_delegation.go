package models

import "time"

// WorkflowDelegation : pendant [StartAt, EndAt], DelegateID peut décider à la place de DelegatorID
// sur les étapes où celui-ci est approbateur.
type WorkflowDelegation struct {
	ID          uint       `gorm:"primarykey" json:"id"`
	DelegatorID uint       `gorm:"index;not null" json:"delegator_id"`
	DelegateID  uint       `gorm:"index;not null" json:"delegate_id"`
	StartAt     time.Time  `json:"start_at"`
	EndAt       time.Time  `json:"end_at"`
	Reason      string     `gorm:"size:255" json:"reason"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`

	Delegator *User `gorm:"foreignKey:DelegatorID" json:"delegator,omitempty"`
	Delegate  *User `gorm:"foreignKey:DelegateID" json:"delegate,omitempty"`
}

func (WorkflowDelegation) TableName() string { return "workflow_delegations" }

// ActiveAt indique si la délégation est en vigueur à l'instant t.
func (d WorkflowDelegation) ActiveAt(t time.Time) bool {
	return d.RevokedAt == nil && !t.Before(d.StartAt) && !t.After(d.EndAt)
}
