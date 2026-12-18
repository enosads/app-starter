package db_test

import (
	"context"
	"testing"

	"github.com/enosads/app-starter/backend/internal/db"
	"github.com/enosads/app-starter/backend/internal/db/dbtest"
)

func TestPoolLimitsHowLongAQueryRuns(t *testing.T) {
	for url, want := range map[string]string{"": "15s", "&statement_timeout=2000": "2s"} {
		pool, err := db.NewPool(context.Background(), dbtest.Scratch(t)+url)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		var got string
		if err := pool.QueryRow(context.Background(), "show statement_timeout").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("statement_timeout with %q = %s, want %s", url, got, want)
		}
	}
}
