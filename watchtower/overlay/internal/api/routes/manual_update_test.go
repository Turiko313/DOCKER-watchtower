package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/watchtower/internal/container/filters"
	"github.com/nicholas-fedor/watchtower/internal/observability/metrics"
	"github.com/nicholas-fedor/watchtower/internal/update/schedule"
	"github.com/nicholas-fedor/watchtower/internal/container/filters/mocks"
	updateParams "github.com/nicholas-fedor/watchtower/internal/update/params"
	updateConfig "github.com/nicholas-fedor/watchtower/internal/settings/config/update"
)

func TestDashboardManualUpdatePolicy(t *testing.T) {
	app := testApp()
	rejected := func(filters.FilterableContainer) bool { return false }
	opts := Options{
		Filter: rejected,
		BaseParams: updateParams.Params{Filter: rejected, Policy: updateConfig.Policy{MonitorOnly: true}, NoRestart: true, LabelEnable: true},
		DefaultMetrics: func() *metrics.Metrics { return testMetrics },
		UpdateLock: schedule.NewUpdateLock(),
	}
	called := false
	opts.RunUpdatesWithNotifications = func(ctx context.Context, filter filters.Filter, params updateParams.Params) *metrics.Metric {
		called = true
		assert.True(t, updateConfig.IsManualUpdate(ctx))
		assert.True(t, params.ManualUpdate)
		assert.False(t, params.MonitorOnly)
		assert.False(t, params.NoRestart)
		assert.False(t, params.LabelEnable)
		for _, name := range []string{"/app.one", "/appXone", "/app.one-other"} {
			c := new(mocks.MockFilterableContainer)
			c.On("Name").Return(name)
			assert.Equal(t, name == "/app.one", filter(c))
			assert.Equal(t, name == "/app.one", params.Filter(c))
		}
		return &metrics.Metric{Scanned: 1}
	}
	registerManualUpdateRoute(t.Context(), app, testAuthMiddleware(), opts)
	req := httptest.NewRequest(http.MethodPost, "/v1/manual-update?container=%5Eapp%5C.one%24", nil)
	req.Header.Set("Authorization", "Bearer test")
	response, err := app.Test(req)
	require.NoError(t, err)
	defer response.Body.Close()
	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.True(t, called)
	assert.True(t, opts.BaseParams.MonitorOnly)
	assert.True(t, opts.BaseParams.LabelEnable)
	assert.False(t, opts.Filter(nil))
	assert.False(t, updateConfig.IsManualUpdate(context.Background()))
}

func TestDashboardManualUpdateRejectsUntargetedRequests(t *testing.T) {
	app := testApp()
	opts := Options{UpdateLock: schedule.NewUpdateLock()}
	registerManualUpdateRoute(t.Context(), app, testAuthMiddleware(), opts)
	for _, query := range []string{"", "?container=", "?container=app&async=true", "?image=app"} {
		req := httptest.NewRequest(http.MethodPost, "/v1/manual-update"+query, nil)
		req.Header.Set("Authorization", "Bearer test")
		response, err := app.Test(req)
		require.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
		response.Body.Close()
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/manual-update?container=app", nil)
	response, err := app.Test(req)
	require.NoError(t, err)
	defer response.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
}
