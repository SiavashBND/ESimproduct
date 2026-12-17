package db_test

import (
	"context"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/db"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/testutil"
)

// TestMigrationsRoundTrip proves every migration applies, rolls back (down) and re-applies.
func TestMigrationsRoundTrip(t *testing.T) {
	pool := testutil.NewDB(t) // already migrated up
	cfg := pool.Config().ConnConfig
	u := url.URL{Scheme: "postgres", User: url.UserPassword(cfg.User, cfg.Password), Host: cfg.Host + ":" + strconv.Itoa(int(cfg.Port)), Path: "/" + cfg.Database, RawQuery: "sslmode=disable"}

	ctx := context.Background()
	count := func() int {
		var n int
		require.NoError(t, pool.QueryRow(ctx, "select count(*) from information_schema.tables where table_schema='public'").Scan(&n))
		return n
	}
	full := count()
	for i := 0; i < 6; i++ { // down all six migrations
		require.NoError(t, db.MigrateDown(ctx, u.String()))
	}
	require.Less(t, count(), full)
	require.Equal(t, 1, count(), "only goose's version table remains")
	require.NoError(t, db.Migrate(ctx, u.String()))
	require.Equal(t, full, count())

	var perms int
	require.NoError(t, pool.QueryRow(ctx, "select count(*) from permissions where code like 'devices:%'").Scan(&perms))
	require.Equal(t, 2, perms)
	require.NoError(t, pool.QueryRow(ctx, "select count(*) from permissions where code like 'lines:%'").Scan(&perms))
	require.Equal(t, 2, perms)
	require.NoError(t, pool.QueryRow(ctx, "select count(*) from permissions where code like 'email:%'").Scan(&perms))
	require.Equal(t, 2, perms)
}
