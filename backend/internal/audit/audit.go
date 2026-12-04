// Package audit writes the immutable audit trail. Entries are written in the SAME
// transaction as the mutation they describe, so a change can never commit without
// its audit record (and vice versa).
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/backend/internal/db"
)

// Meta is the request-scoped actor information captured by middleware.
type Meta struct {
	ActorUserID *uuid.UUID
	ActorRole   string // tier name, or "SYSTEM"
	IP          *netip.Addr
	UserAgent   string
	RequestID   string
}

// System returns Meta for background/system actions.
func System(requestID string) Meta { return Meta{ActorRole: "SYSTEM", RequestID: requestID} }

type Entry struct {
	CompanyID  *uuid.UUID
	Action     string // e.g. COMPANY_SUBMITTED, LOGIN_SUCCESS
	EntityType string
	EntityID   string
	Previous   any // marshalled to JSONB; nil -> NULL
	New        any
	Reason     string
}

type metaKey struct{}

// WithMeta stores request metadata in ctx for services to pick up.
func WithMeta(ctx context.Context, m Meta) context.Context {
	return context.WithValue(ctx, metaKey{}, m)
}

func MetaFrom(ctx context.Context) Meta {
	if m, ok := ctx.Value(metaKey{}).(Meta); ok {
		return m
	}
	return Meta{ActorRole: "SYSTEM"}
}

// Record inserts an audit row using the transaction-bound queries.
func Record(ctx context.Context, q *db.Queries, e Entry) error {
	m := MetaFrom(ctx)
	prev, err := marshal(e.Previous)
	if err != nil {
		return fmt.Errorf("audit: marshal previous: %w", err)
	}
	next, err := marshal(e.New)
	if err != nil {
		return fmt.Errorf("audit: marshal new: %w", err)
	}
	at := db.ActorTypeUSER
	if m.ActorUserID == nil && m.ActorRole == "SYSTEM" {
		at = db.ActorTypeSYSTEM
	}
	var reason, ua, rid *string
	if e.Reason != "" {
		reason = &e.Reason
	}
	if m.UserAgent != "" {
		ua = &m.UserAgent
	}
	if m.RequestID != "" {
		rid = &m.RequestID
	}
	role := m.ActorRole
	if role == "" {
		role = "SYSTEM"
	}
	if err := q.InsertAuditLog(ctx, db.InsertAuditLogParams{
		CompanyID:      e.CompanyID,
		ActorType:      at,
		ActorUserID:    m.ActorUserID,
		ActorRole:      role,
		Action:         e.Action,
		EntityType:     e.EntityType,
		EntityID:       e.EntityID,
		PreviousValues: prev,
		NewValues:      next,
		Reason:         reason,
		IpAddress:      m.IP,
		UserAgent:      ua,
		RequestID:      rid,
	}); err != nil {
		return fmt.Errorf("audit: insert: %w", err)
	}
	return nil
}

func marshal(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}
