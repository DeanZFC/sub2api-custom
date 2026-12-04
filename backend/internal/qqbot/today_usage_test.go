package qqbot

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func todayUsageStatsRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"records", "qualified", "input", "output", "read", "write", "cost", "standard_cost", "wallet", "subscription", "average_ms", "cache_hit_rate"})
}

func TestTodayUsageSendsPrivateCard(t *testing.T) {
	for _, test := range []struct {
		command string
		empty   bool
	}{{"/今日用量", false}, {"看看我今天的用量", true}} {
		t.Run(test.command, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			c := accountQueryConfig()
			j := usageRecordsTestJob(c)
			j.EventType = groupAtMessageCreate
			s := New(db, nil, false, nil)
			at := time.Now().Add(-time.Hour)
			mock.ExpectBegin()
			expectUsageIdentity(mock, c, 42, at)
			stats := todayUsageStatsRows()
			if test.empty {
				stats.AddRow(0, 0, 0, 0, 0, 0, 0, 0, 0, 0, nil, nil)
			} else {
				stats.AddRow(2722, 2400, 12_700_000, 1_290_000, 400_000_000, 5_260_000, 124.2068, 356.91, 100, 24.2068, 12270, 0.965)
			}
			mock.ExpectQuery("SELECT COUNT").WithArgs(42, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(stats)
			if !test.empty {
				mock.ExpectQuery("SELECT model,").WithArgs(42, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"model", "qualified", "cost"}).AddRow("<private-model>", 2400, 124.2068))
			}
			mock.ExpectRollback()
			expectUsageDelivery(t, mock, c, 42, at)
			png := []byte("today-usage-png")
			s.SetUsageRecordsRenderer(usageRecordsRendererFunc(func(_ context.Context, html string) ([]byte, error) {
				require.Contains(t, html, "今日用量")
				if test.empty {
					require.Contains(t, html, "今日暂无使用记录")
					require.Contains(t, html, "缓存命中率 —")
				} else {
					for _, value := range []string{"2,722", "2,400", "419.25M", "缓存合计 405.26M", "96.5%", "$124.2068", "$356.9100", "12.27s", "&lt;private-model&gt;"} {
						require.Contains(t, html, value)
					}
				}
				return png, nil
			}))
			log := usageRecordsTestServer(t, s, "", png)
			require.NoError(t, s.message(context.Background(), c, &j, Event{Content: test.command}))
			require.Equal(t, 1, log.uploads)
			require.Equal(t, 1, log.media)
			require.Empty(t, log.private)
			require.Equal(t, []string{"已私发，请在 QQ 私聊中查看。"}, log.group)
			require.Empty(t, j.ResultText)
			require.Empty(t, j.Image)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
