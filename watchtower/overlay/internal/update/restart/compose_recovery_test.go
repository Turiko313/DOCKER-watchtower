package restart

import (
	"errors"
	"fmt"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	dockerContainer "github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/watchtower/internal/container"
	f "github.com/nicholas-fedor/watchtower/internal/testutil/containerfixture"
	"github.com/nicholas-fedor/watchtower/internal/testutil/modelfixture"
	updateParams "github.com/nicholas-fedor/watchtower/internal/update/params"
	mockRestart "github.com/nicholas-fedor/watchtower/internal/update/restart/mocks"
)

func composeFixture(id string) *container.Container {
	c := modelfixture.Container(f.WithName("/dns"), f.WithID(id), f.WithImageName("dns:latest"),
		f.WithLabels(map[string]string{
			"com.docker.compose.project": "dns", "com.docker.compose.service": "dns",
			"com.docker.compose.container-number": "1", "com.docker.compose.config-hash": "abc",
		}))
	info := c.ContainerInfo()
	info.HostConfig.RestartPolicy.Name = "unless-stopped"
	info.Created = time.Now().Add(-time.Minute).Format(time.RFC3339Nano)
	if id != "old" {
		info.State = &dockerContainer.State{Status: dockerContainer.StateCreated}
	}
	return c
}

func TestComposeFallback(t *testing.T) {
	missing := fmt.Errorf("start: %w", cerrdefs.ErrNotFound)
	for _, mode := range []string{"recover", "stopped", "no restart", "other error", "old present", "changed before start", "start failed"} {
		t.Run(mode, func(t *testing.T) {
			client := mockRestart.NewMockClient(t)
			old, next := composeFixture("old"), composeFixture("current")
			cause := missing
			if mode == "stopped" {
				old.ContainerInfo().State.Running = false
			}
			if mode == "other error" {
				cause = errors.New("timeout")
			}
			if mode == "old present" {
				client.EXPECT().GetContainer(mock.Anything, old.ID()).Return(old, nil).Once()
			}
			if mode == "recover" || mode == "changed before start" || mode == "start failed" {
				for _, id := range []container.ContainerID{"old", "failed"} {
					client.EXPECT().GetContainer(mock.Anything, id).Return(nil, missing).Once()
				}
				client.EXPECT().GetContainer(mock.Anything, container.ContainerID("dns")).Return(next, nil).Once()
				check := composeFixture("current")
				if mode == "changed before start" {
					check.ContainerInfo().State.Status = "exited"
				} else {
					var err error
					if mode == "start failed" {
						err = errors.New("denied")
					}
					client.EXPECT().StartContainerByID(mock.Anything, next.ID()).Return(err).Once()
				}
				client.EXPECT().GetContainer(mock.Anything, next.ID()).Return(check, nil).Once()
			}
			recoverCompose(newTestLogger(t), t.Context(), client, old, "failed",
				updateParams.Params{NoRestart: mode == "no restart"}, cause, errors.Join(missing, missing))
		})
	}
}

func TestComposeRejectsDifferentService(t *testing.T) {
	old := composeFixture("old")
	for _, mutate := range []func(*dockerContainer.InspectResponse){
		func(i *dockerContainer.InspectResponse) { i.Config.Image = "other" },
		func(i *dockerContainer.InspectResponse) {
			i.Config.Labels["com.docker.compose.config-hash"] = "different"
		},
		func(i *dockerContainer.InspectResponse) { i.Config.Labels = nil },
		func(i *dockerContainer.InspectResponse) { i.State.Status = "exited" },
		func(i *dockerContainer.InspectResponse) { i.State.Error = "broken" },
		func(i *dockerContainer.InspectResponse) {
			i.Created = time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
		},
		func(i *dockerContainer.InspectResponse) { i.HostConfig.RestartPolicy.Name = "no" },
	} {
		next := composeFixture("current")
		mutate(next.ContainerInfo())
		require.False(t, sameComposeService(old, next, "failed", time.Now()))
	}
}
