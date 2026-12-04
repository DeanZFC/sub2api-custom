package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/qqbot"
)

type qqBotChannelStatus struct {
	monitor  *ChannelMonitorV2Service
	settings channelMonitorRuntimeReader
	groups   interface {
		ListActive(context.Context) ([]Group, error)
	}
}

func (p *qqBotChannelStatus) ChannelStatus(ctx context.Context) (*qqbot.ChannelStatusReport, error) {
	return p.channelStatus(ctx, "", false)
}

func (p *qqBotChannelStatus) ChannelStatusFiltered(ctx context.Context, platform string, cards bool) (*qqbot.ChannelStatusReport, error) {
	return p.channelStatus(ctx, platform, cards)
}

func (p *qqBotChannelStatus) channelStatus(ctx context.Context, platform string, cards bool) (*qqbot.ChannelStatusReport, error) {
	if p.monitor == nil || p.settings == nil || p.groups == nil {
		return nil, errors.New("channel monitor dependencies unavailable")
	}
	runtime := p.settings.GetChannelMonitorRuntime(ctx)
	if !runtime.Enabled {
		return nil, qqbot.ErrChannelStatusDisabled
	}
	if !runtime.PassiveAggregationAllowed() {
		return nil, qqbot.ErrChannelStatusUnsupported
	}
	cfg, err := p.monitor.getEnabledConfig(ctx)
	if errors.Is(err, ErrChannelMonitorDisabled) {
		return nil, qqbot.ErrChannelStatusDisabled
	}
	if err != nil {
		return nil, err
	}
	var platforms []string
	if platform != "" {
		platforms = []string{platform}
	}
	filter, err := p.monitor.ParseFilter("90m", platforms, nil, nil)
	if err != nil {
		return nil, err
	}
	groups, err := p.groups.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	// Report every active group selected by the operator's monitor configuration.
	// Keep the same group scope for the total and the per-group matrix; a member's
	// personal bindings must not change the station-wide report.
	filter.RestrictGroups = true
	filter.AllowedGroupIDs = make([]int64, 0, len(groups))
	groupNames := make(map[int64]string, len(groups))
	for _, group := range groups {
		if group.ID > 0 && group.IsActive() {
			filter.AllowedGroupIDs = append(filter.AllowedGroupIDs, group.ID)
			groupNames[group.ID] = group.Name
		}
	}
	report := &qqbot.ChannelStatusReport{Platform: platform, ShowThroughput: !runtime.HideThroughput}
	if len(filter.AllowedGroupIDs) == 0 {
		return report, nil
	}
	// Read raw aggregate counters only to distinguish missing samples from zero.
	// Map them immediately to a display-only DTO: no volumes, policies, user data
	// or admin diagnostics leave this adapter. Both queries use one config/filter.
	snapshot, err := p.monitor.repo.GetSnapshot(ctx, filter, *cfg, false)
	if err != nil {
		return nil, err
	}
	matrix, err := p.monitor.repo.GetMatrix(ctx, filter, *cfg, ChannelMonitorV2GroupByPlatformGroup, false)
	if err != nil {
		return nil, err
	}
	if snapshot == nil || matrix == nil {
		return nil, errors.New("channel monitor returned an incomplete report")
	}
	report.UpdatedAt = snapshot.Coverage.DataThrough
	if matrix.Coverage.DataThrough.Before(report.UpdatedAt) {
		report.UpdatedAt = matrix.Coverage.DataThrough
	}
	report.PartialCoverage = !snapshot.Coverage.CoverageComplete || !matrix.Coverage.CoverageComplete
	report.Backfilling = (snapshot.Coverage.Bootstrap != nil && snapshot.Coverage.Bootstrap.Active) ||
		(matrix.Coverage.Bootstrap != nil && matrix.Coverage.Bootstrap.Active)
	minimumSample := NormalizeChannelMonitorV2HealthThresholds(cfg.HealthThresholds).MinimumSample
	report.BucketMinutes = int(filter.Bucket / time.Minute)
	report.Overall = qqBotChannelStatusMetric(snapshot.Metrics, report.ShowThroughput, minimumSample)
	type groupKey struct {
		id       int64
		platform string
	}
	models := map[groupKey][]qqbot.ChannelStatusModel{}
	if cards {
		modelMatrix, err := p.monitor.repo.GetMatrix(ctx, filter, *cfg, ChannelMonitorV2GroupByPlatformGroupModel, false)
		if err != nil {
			return nil, err
		}
		if modelMatrix == nil {
			return nil, errors.New("channel monitor returned an incomplete model report")
		}
		if modelMatrix.Coverage.DataThrough.Before(report.UpdatedAt) {
			report.UpdatedAt = modelMatrix.Coverage.DataThrough
		}
		report.PartialCoverage = report.PartialCoverage || !modelMatrix.Coverage.CoverageComplete
		report.Backfilling = report.Backfilling || (modelMatrix.Coverage.Bootstrap != nil && modelMatrix.Coverage.Bootstrap.Active)
		for _, row := range modelMatrix.Items {
			if row.GroupID == nil || row.Model == "" {
				continue
			}
			key := groupKey{*row.GroupID, row.Platform}
			models[key] = append(models[key], qqbot.ChannelStatusModel{Name: row.Model, Metrics: qqBotChannelStatusMetric(row.Metrics, report.ShowThroughput, minimumSample)})
		}
	}
	counts := make(map[int64]int, len(matrix.Items))
	for _, row := range matrix.Items {
		if row.GroupID != nil {
			counts[*row.GroupID]++
		}
	}
	for _, row := range matrix.Items {
		if row.GroupID == nil {
			continue
		}
		name, ok := groupNames[*row.GroupID]
		if !ok {
			continue
		}
		if strings.TrimSpace(name) == "" {
			name = fmt.Sprintf("分组 %d", *row.GroupID)
		}
		// A mixed-platform group has separate rows on the web matrix. Preserve
		// those aggregates; averaging their rates or P50s would be incorrect.
		if counts[*row.GroupID] > 1 {
			name += "（" + row.Platform + "）"
		}
		metric := qqBotChannelStatusMetric(row.Metrics, report.ShowThroughput, minimumSample)
		health := row.Health.Overall
		if !metric.HasRequests || metric.InsufficientSamples {
			health = "unknown"
		}
		report.Groups = append(report.Groups, qqbot.ChannelStatusGroup{
			Name: name, Platform: row.Platform, RateMultiplier: row.GroupRateMultiplier,
			Metrics: metric, Health: health, History: qqBotChannelStatusHistory(row.Buckets, filter, minimumSample),
			Models: models[groupKey{*row.GroupID, row.Platform}],
		})
	}
	return report, nil
}

// Match the web card's last 20 aligned intervals, including gaps and leading
// padding. Sparse or absent traffic is never painted as healthy.
func qqBotChannelStatusHistory(buckets []ChannelMonitorV2TrendPoint, filter ChannelMonitorV2Filter, minimumSample int64) []string {
	result := make([]string, 20)
	for i := range result {
		result[i] = "unknown"
	}
	if filter.Bucket <= 0 || !filter.End.After(filter.Start) {
		return result
	}
	first := filter.Start.Truncate(filter.Bucket)
	count := int((filter.End.Sub(first) + filter.Bucket - 1) / filter.Bucket)
	visible := min(20, count)
	byStart := make(map[int64]string, len(buckets))
	for _, bucket := range buckets {
		if bucket.Metrics.RequestCount >= minimumSample && bucket.Metrics.RequestCount > 0 {
			byStart[bucket.BucketStart.UnixNano()] = bucket.Health.Overall
		}
	}
	for i := 0; i < visible; i++ {
		at := first.Add(time.Duration(count-visible+i) * filter.Bucket)
		if health := byStart[at.UnixNano()]; health != "" {
			result[20-visible+i] = health
		}
	}
	return result
}

func qqBotChannelStatusMetric(metric ChannelMonitorV2Metric, throughput bool, minimumSample int64) qqbot.ChannelStatusMetric {
	result := qqbot.ChannelStatusMetric{
		HasRequests:         metric.RequestCount > 0,
		InsufficientSamples: metric.RequestCount > 0 && metric.RequestCount < minimumSample,
		ErrorRate:           metric.ErrorRate,
		TTFTP50Ms:           metric.TTFT.P50Ms,
		OutputTPS:           metric.OutputTPS,
	}
	if metric.CacheRateDenominator > 0 {
		rate := metric.CacheRate
		result.CacheRate = &rate
	}
	if throughput {
		result.RPM = metric.RPM
		result.TokensPerSecond = metric.TPM / 60
	}
	return result
}
