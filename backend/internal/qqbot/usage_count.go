package qqbot

// Use a numeric SQL literal for the strict per-request comparison. Filtering
// only COUNT preserves all recorded costs, tokens, active days and model totals.
const qualifyingUsageCost = "0.001"
const qualifyingUsageCountSQL = "COUNT(*) FILTER (WHERE actual_cost > " + qualifyingUsageCost + ")"
const qualifyingUsageDescription = "单次实际计费金额 > USD " + qualifyingUsageCost
