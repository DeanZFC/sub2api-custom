package repository

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupListPlatformCounts(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo := newGroupRepositoryWithSQL(nil, db)
	// The total includes inactive groups and must not be subject to a page limit.
	query := regexp.QuoteMeta("SELECT platform, COUNT(*) FROM groups WHERE deleted_at IS NULL GROUP BY platform ORDER BY platform")
	rows := sqlmock.NewRows([]string{"platform", "count"}).AddRow("composite", 2).AddRow("openai", 1001)
	mock.ExpectQuery(query).WillReturnRows(rows).RowsWillBeClosed()
	got, err := repo.ListPlatformCounts(context.Background())
	require.NoError(t, err)
	require.Equal(t, []service.GroupPlatformCount{{Platform: "composite", Count: 2}, {Platform: "openai", Count: 1001}}, got)

	rows = sqlmock.NewRows([]string{"platform", "count"}).AddRow("openai", 2).AddRow("other", 4).
		RowError(1, errors.New("query interrupted"))
	mock.ExpectQuery(query).WillReturnRows(rows).RowsWillBeClosed()
	got, err = repo.ListPlatformCounts(context.Background())
	require.EqualError(t, err, "query interrupted")
	require.Nil(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}
