package payroll

import (
	"context"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the persistence available inside one payroll unit of work: a single tenant
// (row-level-security) transaction in which a run's items, reservations, audit rows and
// outbox events commit or roll back together. Lookups that find nothing return
// domain.ErrNoRows unless documented as optional (nil result).
type Tx interface {
	MasterTx
	StructureTx
	TemplateTx
	LoaderTx
	TaxDeclTx
	ComputeTx
	ManualTx
	HoldTx
	ProofTx
	SettleTx
	RunTx
	PayslipTx
	DispatchTx
	ExportTx
	AnnualTx
	RetroTx
	PaymentTx
}

// UnitOfWork runs fn in one tenant transaction for the actor and seeds the company's
// payroll defaults on first use. A non-nil error from fn rolls everything back; storage
// errors come back as typed domain errors.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}
