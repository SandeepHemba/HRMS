package inventory

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the set of persistence operations available inside one atomic, tenant-scoped
// unit of work. Lookups that find nothing return domain.ErrNoRows. Everything written
// through it (stock balance, ledger, vouchers, audit rows) commits or rolls back together.
type Tx interface {
	Audit(ctx context.Context, e domain.AuditEntry) error

	// EmployeeByUser resolves the caller's employee profile.
	EmployeeByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	// EmployeeVisible reports whether the employee exists in the caller's company.
	EmployeeVisible(ctx context.Context, id uuid.UUID) (bool, error)
	// EmployeeIssueInfo returns the employee's status and designation.
	EmployeeIssueInfo(ctx context.Context, id uuid.UUID) (status string, designation uuid.UUID, err error)
	EmployeeDesignation(ctx context.Context, id uuid.UUID) (uuid.UUID, error)

	// ---- masters ----
	ListGroups(ctx context.Context) ([]GroupView, error)
	GroupForUpdate(ctx context.Context, id uuid.UUID) (GroupView, error)
	InsertGroup(ctx context.Context, w GroupWrite) (GroupView, error)
	UpdateGroup(ctx context.Context, id uuid.UUID, w GroupWrite) (GroupView, error)

	ListItems(ctx context.Context) ([]ItemView, error)
	ItemForUpdate(ctx context.Context, id uuid.UUID) (ItemView, error)
	InsertItem(ctx context.Context, w ItemWrite) (ItemView, error)
	UpdateItem(ctx context.Context, id uuid.UUID, w ItemWrite) (ItemView, error)
	ItemSizing(ctx context.Context, id uuid.UUID) (ItemSizing, error)
	ItemUnitCost(ctx context.Context, id uuid.UUID) (int64, error)
	// SizedStockExists reports whether any sized stock has ever moved for the item.
	SizedStockExists(ctx context.Context, itemID uuid.UUID) (bool, error)

	ListStores(ctx context.Context) ([]StoreView, error)
	StoreForUpdate(ctx context.Context, id uuid.UUID) (StoreView, error)
	InsertStore(ctx context.Context, w StoreWrite) (StoreView, error)
	UpdateStore(ctx context.Context, id uuid.UUID, w StoreWrite) (StoreView, error)
	StoreActive(ctx context.Context, id uuid.UUID) (bool, error)

	ListSlabs(ctx context.Context) ([]SlabView, error)
	SlabForUpdate(ctx context.Context, id uuid.UUID) (SlabView, error)
	InsertSlab(ctx context.Context, w SlabWrite) (SlabView, error)
	UpdateSlab(ctx context.Context, id uuid.UUID, w SlabWrite) (SlabView, error)

	ListParties(ctx context.Context, partyType string) ([]PartyView, error)
	PartyForUpdate(ctx context.Context, id uuid.UUID) (PartyView, error)
	InsertSupplier(ctx context.Context, w PartyWrite) (PartyView, error)
	UpdateSupplier(ctx context.Context, id uuid.UUID, w PartyWrite) (PartyView, error)
	// PartyRef returns an active party's name, state and type.
	PartyRef(ctx context.Context, id uuid.UUID) (PartyRef, error)
	PartyForEmployee(ctx context.Context, employeeID uuid.UUID) (uuid.UUID, error)
	CreateEmployeeParty(ctx context.Context, employeeID uuid.UUID) (uuid.UUID, error)

	// ---- stock ----
	// DebitStock removes n units; it reports false (and changes nothing) when the balance
	// would go below zero. The guard is part of the same statement, so it holds under
	// concurrency.
	DebitStock(ctx context.Context, storeID, itemID uuid.UUID, size string, n int) (bool, error)
	CreditStock(ctx context.Context, storeID, itemID uuid.UUID, size string, n int) error
	AppendLedger(ctx context.Context, m Movement) error
	Balances(ctx context.Context, storeID, itemID *uuid.UUID) ([]BalanceRow, error)
	Ledger(ctx context.Context, f LedgerFilter) ([]LedgerRow, error)

	// ---- vouchers ----
	CompanyState(ctx context.Context) (string, error)
	ItemTax(ctx context.Context, itemID uuid.UUID) (ItemTax, error)
	NextVoucherNo(ctx context.Context, voucherType string) (int, error)
	InsertVoucher(ctx context.Context, v VoucherRecord) (uuid.UUID, error)
	InsertVoucherLine(ctx context.Context, voucherID uuid.UUID, l VoucherLine) error
	InsertPartyLedger(ctx context.Context, partyID, voucherID uuid.UUID, date time.Time, debit, credit int64, narration string) error
	ListVouchers(ctx context.Context, f VoucherFilter) ([]VoucherView, error)
	Voucher(ctx context.Context, id uuid.UUID) (VoucherView, error)
	VoucherLines(ctx context.Context, id uuid.UUID) ([]VoucherLine, error)

	// ---- entitlements, allocations, sizes ----
	ListEntitlements(ctx context.Context) ([]EntitlementView, error)
	UpsertEntitlement(ctx context.Context, in EntitlementInput) error
	DeleteEntitlement(ctx context.Context, id uuid.UUID) (bool, error)
	// EntitlementCycle returns the replacement cycle of a designation's entitlement, if any.
	EntitlementCycle(ctx context.Context, designation, itemID uuid.UUID) (days int, found bool, err error)

	InsertAllocation(ctx context.Context, a NewAllocation) (uuid.UUID, error)
	Allocation(ctx context.Context, id uuid.UUID) (AllocationView, error)
	AllocationForUpdate(ctx context.Context, id uuid.UUID) (AllocationState, error)
	ListAllocations(ctx context.Context, employeeID *uuid.UUID, status string) ([]AllocationView, error)
	RecordReturn(ctx context.Context, id uuid.UUID, n int, status, note string) error
	ConfirmAllocation(ctx context.Context, id, by, employeeID uuid.UUID) (bool, error)

	ListSizes(ctx context.Context, employeeID uuid.UUID) ([]SizeView, error)
	UpsertSize(ctx context.Context, employeeID uuid.UUID, key, size string) error

	// ---- replacement requests and recoveries ----
	HeldAllocation(ctx context.Context, id, employeeID uuid.UUID) (HeldAllocation, error)
	OpenRequestCount(ctx context.Context, allocationID uuid.UUID) (int, error)
	InsertRequest(ctx context.Context, r NewRequest) (uuid.UUID, error)
	Request(ctx context.Context, id uuid.UUID) (RequestView, error)
	RequestForUpdate(ctx context.Context, id uuid.UUID) (RequestView, error)
	ListRequests(ctx context.Context, status string, employeeID *uuid.UUID) ([]RequestView, error)
	RejectRequest(ctx context.Context, id, by uuid.UUID, notes string) error
	ResolveRequest(ctx context.Context, id uuid.UUID, status string, chargeable bool, charge int64, by uuid.UUID, notes string) error

	InsertRecovery(ctx context.Context, employeeID uuid.UUID, source string, sourceID uuid.UUID, amount int64, note string) (uuid.UUID, error)
	ListRecoveries(ctx context.Context, status string, employeeID *uuid.UUID) ([]RecoveryView, error)
	RecoveryForUpdate(ctx context.Context, id uuid.UUID) (status string, reserved int64, err error)
	WaiveRecovery(ctx context.Context, id uuid.UUID, reason string) error

	// ---- statements ----
	PartyIdentity(ctx context.Context, id uuid.UUID) (name, partyType string, err error)
	PartyOpeningBalance(ctx context.Context, partyID uuid.UUID, before time.Time) (int64, error)
	PartyLedgerEntries(ctx context.Context, partyID uuid.UUID, from, to time.Time) ([]PartyLedgerRow, error)
	CashVouchers(ctx context.Context, voucherType string, from, to time.Time) ([]CashRow, error)
	StockMovement(ctx context.Context, storeID *uuid.UUID, from, to time.Time) ([]StockRow, error)
	GSTSummary(ctx context.Context, voucherType string, byHSN bool, from, to time.Time) ([]GSTRow, error)
}

// UnitOfWork runs fn atomically in one tenant (RLS) transaction for the actor. A domain
// error returned by fn rolls the transaction back and is returned unchanged; storage
// errors are mapped to typed domain errors using what as the subject.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}
