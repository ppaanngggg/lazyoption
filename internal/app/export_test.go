package app

import (
	"context"

	"lazyoption/internal/store"
)

// RunScheduledStrategyForTest exposes runScheduledStrategy to external package app_test tests
// without adding a manual scan API to production builds.
func (s *Service) RunScheduledStrategyForTest(ctx context.Context, strategyID int64) (store.ScanRunRecord, error) {
	return s.runScheduledStrategy(ctx, strategyID)
}
