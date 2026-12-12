package payroll

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ManualRecord is a one-off line an administrator added to an employee's payslip in a run.
type ManualRecord struct {
	ID    uuid.UUID `json:"id"`
	Emp   uuid.UUID `json:"employee_id"`
	Type  string    `json:"line_type"` // EARNING or DEDUCTION
	Head  *string   `json:"head_code"` // the salary head it is booked to; nil for a free-text line
	Label string    `json:"label"`
	// Amount is the whole amount for this month; it is never prorated.
	Amount int64  `json:"amount_paise"`
	Note   string `json:"note"`
}

// ManualInput is the request to add or change a manual line.
type ManualInput struct {
	EmployeeID  uuid.UUID `json:"employee_id"` // ignored on change
	LineType    string    `json:"line_type" binding:"required,oneof=EARNING DEDUCTION"`
	HeadCode    string    `json:"head_code" binding:"max=20"`
	Label       string    `json:"label" binding:"max=80"`
	AmountPaise int64     `json:"amount_paise" binding:"required,min=1,max=1000000000"`
	Note        string    `json:"note" binding:"required,max=300"`
}

// ManualTx is the persistence behind manual payslip lines.
type ManualTx interface {
	InsertManualLine(ctx context.Context, run, by uuid.UUID, r ManualRecord) (uuid.UUID, error)
	// UpdateManualLine and DeleteManualLine return the line as it was; domain.ErrNoRows when the run has no such line.
	UpdateManualLine(ctx context.Context, run uuid.UUID, r ManualRecord) (ManualRecord, error)
	DeleteManualLine(ctx context.Context, run, id uuid.UUID) (ManualRecord, error)
}

// manualInputs turns the stored lines of one employee into engine lines. A line booked to a salary head
// takes that head's tax and statutory flags; a free-text earning is taxable and outside PF, ESIC and PT.
func manualInputs(rows []ManualRecord, heads map[string]HeadView) []engine.ManualLine {
	out := make([]engine.ManualLine, 0, len(rows))
	for i, r := range rows {
		l := engine.ManualLine{Code: "MANUAL_" + strconv.Itoa(i+1), Name: r.Label, Note: r.Note, Type: engine.HeadType(r.Type), Amount: r.Amount, Taxable: r.Type == "EARNING"}
		if r.Head != nil {
			if h, ok := heads[*r.Head]; ok && r.Type == "EARNING" {
				l.Taxable, l.PFWage, l.ESIWage, l.PTWage = h.IsTaxable, h.IsPFWage, h.IsESIWage, h.IsPTWage
			}
		}
		out = append(out, l)
	}
	return out
}

// manualRecord validates the request against the company's salary heads.
func manualRecord(ctx context.Context, tx Tx, in ManualInput) (ManualRecord, error) {
	r := ManualRecord{Emp: in.EmployeeID, Type: in.LineType, Label: strings.TrimSpace(in.Label), Amount: in.AmountPaise, Note: strings.TrimSpace(in.Note)}
	if len([]rune(r.Note)) < 3 {
		return r, domerr.Validation(map[string]string{"note": "give the reason (at least 3 characters)"})
	}
	if code := strings.ToUpper(strings.TrimSpace(in.HeadCode)); code != "" {
		heads, err := tx.Heads(ctx, true)
		if err != nil {
			return r, err
		}
		found := false
		for _, h := range heads {
			if h.Code == code && h.HeadType == in.LineType && h.CalcType != "STATUTORY" {
				found = true
				if r.Label == "" {
					r.Label = h.Name
				}
			}
		}
		if !found {
			return r, domerr.Validation(map[string]string{"head_code": "choose an active, non-statutory " + strings.ToLower(in.LineType) + " head"})
		}
		r.Head = &code
	}
	if r.Label == "" {
		return r, domerr.Validation(map[string]string{"label": "enter a label or choose a salary head"})
	}
	return r, nil
}

// changeDraft runs one change to the manual lines of a DRAFT run and recalculates the run in the same
// transaction, so what is stored and what is shown can never differ.
func (s *Service) changeDraft(ctx context.Context, a domain.Actor, runID uuid.UUID, fn func(context.Context, Tx, uuid.UUID) error) (out RunDetail, err error) {
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		run, err := tx.RunForUpdate(ctx, runID)
		if err != nil {
			return err
		}
		if run.Status != "DRAFT" {
			return domerr.Conflict("manual lines can only change while the run is a DRAFT (this one is " + run.Status + ")")
		}
		if err := fn(ctx, tx, cid); err != nil {
			return err
		}
		if out, err = s.buildDraft(ctx, tx, cid, runID, run.PayMonth, run.PayYear, true); err != nil {
			return err
		}
		out.Items, err = loadItems(ctx, tx, runID, true)
		if err != nil {
			return err
		}
		out.Overrides, err = tx.ManualLines(ctx, run.PayMonth, run.PayYear)
		return err
	})
	return
}

// AddManualLine adds a one-off earning or deduction to an employee of a DRAFT run.
func (s *Service) AddManualLine(ctx context.Context, a domain.Actor, runID uuid.UUID, in ManualInput) (RunDetail, error) {
	return s.changeDraft(ctx, a, runID, func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		r, err := manualRecord(ctx, tx, in)
		if err != nil {
			return err
		}
		items, err := tx.RunItems(ctx, runID)
		if err != nil {
			return err
		}
		onRun := false
		for _, it := range items {
			onRun = onRun || it.EmployeeID == in.EmployeeID
		}
		if !onRun {
			return domerr.Validation(map[string]string{"employee_id": "this employee has no payslip in the run"})
		}
		if r.ID, err = tx.InsertManualLine(ctx, runID, a.UserID, r); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PAYROLL_MANUAL_LINE_ADDED", "payroll_runs", runID.String(), nil, r, r.Note)
	})
}

// UpdateManualLine changes a manual line of a DRAFT run.
func (s *Service) UpdateManualLine(ctx context.Context, a domain.Actor, runID, lineID uuid.UUID, in ManualInput) (RunDetail, error) {
	return s.changeDraft(ctx, a, runID, func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		r, err := manualRecord(ctx, tx, in)
		if err != nil {
			return err
		}
		r.ID = lineID
		prev, err := tx.UpdateManualLine(ctx, runID, r)
		if err != nil {
			return err
		}
		r.Emp = prev.Emp
		return audit(ctx, tx, cid, "PAYROLL_MANUAL_LINE_CHANGED", "payroll_runs", runID.String(), prev, r, r.Note)
	})
}

// DeleteManualLine removes a manual line of a DRAFT run.
func (s *Service) DeleteManualLine(ctx context.Context, a domain.Actor, runID, lineID uuid.UUID) (RunDetail, error) {
	return s.changeDraft(ctx, a, runID, func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.DeleteManualLine(ctx, runID, lineID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PAYROLL_MANUAL_LINE_REMOVED", "payroll_runs", runID.String(), prev, nil, "")
	})
}
