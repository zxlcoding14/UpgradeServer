//go:build !postgres

package store

import (
	"context"
	"errors"
)

// OpenPostgres is the no-dependency stub used by the default build. To enable
// PostgreSQL, fetch the dependency and rebuild with the postgres tag:
//
//	go get github.com/jackc/pgx/v5 && go mod tidy
//	go build -tags postgres ./cmd/upgrade-server
func OpenPostgres(ctx context.Context, databaseURL string) (Store, error) {
	return nil, errors.New("this build has no postgres store; rebuild with `-tags postgres`")
}
