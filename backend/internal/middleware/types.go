package middleware

import "github.com/jackc/pgx/v5"

// pgxTx aliases pgx.Tx for brevity in callbacks that ignore the transaction.
type pgxTx = pgx.Tx
