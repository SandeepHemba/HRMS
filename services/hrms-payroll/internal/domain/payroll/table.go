package payroll

import (
	"io"

	"github.com/SandeepHemba/HRMS/shared/tabular"
)

// Tabular report types are shared with the other services; the aliases keep the export
// builders readable.
type (
	Table = tabular.Table
	Cell  = tabular.Cell
)

var (
	T  = tabular.T
	N  = tabular.N
	NR = tabular.NR
)

// Rupees formats paise as a rupee amount with two decimals.
func Rupees(p int64) string { return tabular.Rupees(p) }

// WriteCSV writes tables as CSV (formula-injection safe).
func WriteCSV(w io.Writer, t []Table) error { return tabular.WriteCSV(w, t) }

// WriteXLSX writes tables as a spreadsheet.
func WriteXLSX(w io.Writer, t []Table) error { return tabular.WriteXLSX(w, t) }
