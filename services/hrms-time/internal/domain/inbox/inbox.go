// Package inbox is a user's own in-app notifications. They are written by the domains that cause them,
// in the same transaction as the change; here they are only listed and marked read.
package inbox

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Item is one notification.
type Item struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Link      string     `json:"link"` // a path in the web app
	ReadAt    *time.Time `json:"read_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// Box is the newest notifications and how many are unread in total.
type Box struct {
	Items  []Item `json:"items"`
	Unread int    `json:"unread"`
}

// Repository reads and marks notifications, always for one user.
type Repository interface {
	List(ctx context.Context, a domain.Actor, limit int) (Box, error)
	// MarkRead marks the given notifications of the user read; none given means all of them.
	MarkRead(ctx context.Context, a domain.Actor, ids []uuid.UUID) error
}

// Service serves the caller's own inbox.
type Service struct{ Repo Repository }

const pageSize = 30

// List returns the caller's newest notifications.
func (s *Service) List(ctx context.Context, a domain.Actor) (Box, error) {
	return s.Repo.List(ctx, a, pageSize)
}

// MarkRead marks some or all of the caller's notifications read.
func (s *Service) MarkRead(ctx context.Context, a domain.Actor, ids []uuid.UUID) error {
	return s.Repo.MarkRead(ctx, a, ids)
}
