package sql

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var errTransactionsUnsupported = errors.New("database does not support transactions")

// InsertUserWithUserProviderChecked runs check after a successful insert and
// rolls back the signup if the check fails.
func (q *Queries) InsertUserWithUserProviderChecked(
	ctx context.Context, arg InsertUserWithUserProviderParams, check func() error,
) (uuid.UUID, error) {
	conn, ok := q.db.(interface {
		Begin(ctx context.Context) (pgx.Tx, error)
	})
	if !ok {
		return uuid.Nil, errTransactionsUnsupported
	}

	var userID uuid.UUID

	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		id, err := q.WithTx(tx).InsertUserWithUserProvider(ctx, arg)
		if err != nil {
			return err
		}

		userID = id

		return check()
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("checked provider signup: %w", err)
	}

	return userID, nil
}
