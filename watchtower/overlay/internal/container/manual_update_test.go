package container

import (
	"testing"

	dockerContainer "github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/watchtower/internal/container/labels"
	updateConfig "github.com/nicholas-fedor/watchtower/internal/settings/config/update"
)

func TestDashboardManualUpdateIgnoresMonitoringLabels(t *testing.T) {
	c := &Container{containerInfo: &dockerContainer.InspectResponse{
		Name: "/manual", Config: &dockerContainer.Config{Labels: map[string]string{
			labels.MonitorOnly: "true", labels.NoPull: "true", labels.CooldownDelay: "24h",
		}},
	}}
	assert.True(t, c.IsMonitorOnly(updateConfig.Policy{}))
	assert.True(t, c.IsNoPull(updateConfig.Policy{}))
	params := updateConfig.Policy{ManualUpdate: true}
	assert.False(t, c.IsMonitorOnly(params))
	assert.False(t, c.IsNoPull(params))
	assert.Zero(t, c.CooldownDelay(params))
	// An explicit process-level no-pull policy still supports local-only images.
	params.NoPull = true
	assert.True(t, c.IsNoPull(params))
}
