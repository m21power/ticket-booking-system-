package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"ticket-booking-system/internal/infrastructure/persistence/postgres"
	"ticket-booking-system/tests/integration/testdb"
)

func TestTxManager_CommitAndRollback(t *testing.T) {
	db := testdb.New(t)
	require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS tx_probe (id int PRIMARY KEY)`).Error)
	t.Cleanup(func() { db.Exec(`DROP TABLE IF EXISTS tx_probe`) })
	db.Exec(`TRUNCATE tx_probe`)

	tm := postgres.NewTxManager(db)
	ctx := context.Background()

	// Commit path
	err := tm.WithinTransaction(ctx, func(ctx context.Context) error {
		return postgres.DBFromContext(ctx, db).Exec(`INSERT INTO tx_probe VALUES (1)`).Error
	})
	require.NoError(t, err)

	// Rollback path
	boom := errors.New("boom")
	err = tm.WithinTransaction(ctx, func(ctx context.Context) error {
		if e := postgres.DBFromContext(ctx, db).Exec(`INSERT INTO tx_probe VALUES (2)`).Error; e != nil {
			return e
		}
		return boom
	})
	require.ErrorIs(t, err, boom)

	var count int64
	db.Raw(`SELECT count(*) FROM tx_probe`).Scan(&count)
	require.Equal(t, int64(1), count, "row 2 must have been rolled back")
}
