package sql

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrEntraIDAlreadyLinked means the account already has an Entra identity or
// the subject belongs to another account.
var ErrEntraIDAlreadyLinked = errors.New("account or Entra identity already linked")

var errNoBeginTx = errors.New("automatic Entra linking requires transaction support")

// TxBeginner starts a transaction with an explicit isolation level.
//
//go:generate mockgen -package mock -destination mock/entraid.go . TxBeginner
type TxBeginner interface {
	BeginTx(ctx context.Context, options pgx.TxOptions) (pgx.Tx, error)
}

// AutoLinkEntraIDParams binds a subject to the account and email found at sign-in.
type AutoLinkEntraIDParams struct {
	UserID         uuid.UUID
	Email          string
	ProviderUserID string
}

// AutoLinkEntraID returns the locked account only after its first link commits.
// A missing or no longer eligible account yields pgx.ErrNoRows.
func (q *Queries) AutoLinkEntraID(
	ctx context.Context,
	arg AutoLinkEntraIDParams,
) (AuthUser, error) {
	db, ok := q.db.(TxBeginner)
	if !ok {
		return AuthUser{}, errNoBeginTx
	}

	var (
		user AuthUser
		opts pgx.TxOptions
	)

	// READ COMMITTED gives the insert a fresh snapshot after the lock wait.
	opts.IsoLevel = pgx.ReadCommitted

	err := pgx.BeginTxFunc(ctx, db, opts, func(tx pgx.Tx) error {
		queries := q.WithTx(tx)

		locked, err := queries.lockEntraIDUser(ctx, lockEntraIDUserParams{
			UserID: arg.UserID,
			Email:  Text(arg.Email),
		})
		if err != nil {
			return fmt.Errorf("locking eligible Entra user: %w", err)
		}

		inserted, err := queries.insertFirstEntraID(ctx, insertFirstEntraIDParams{
			UserID:         locked.ID,
			ProviderUserID: arg.ProviderUserID,
		})
		if err != nil {
			return fmt.Errorf("inserting first Entra identity: %w", err)
		}

		if inserted == 0 {
			return ErrEntraIDAlreadyLinked
		}

		user = locked

		return nil
	})
	if err != nil {
		return AuthUser{}, fmt.Errorf("automatically linking Entra identity: %w", err)
	}

	return user, nil
}
