package restart

import (
	"context"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/rs/zerolog"

	"github.com/nicholas-fedor/watchtower/internal/container"
	updateParams "github.com/nicholas-fedor/watchtower/internal/update/params"
)

// A concurrent Compose recreation may invalidate both IDs. Never create or
// remove anything here. Keep the failed update visible even after recovery.
func recoverCompose(log *zerolog.Logger, ctx context.Context, client Client, source *container.Container,
	failedID container.ContainerID, config updateParams.Params, cause, rollback error) {
	if failedID == "" || !cerrdefs.IsNotFound(cause) || !cerrdefs.IsNotFound(rollback) ||
		config.NoRestart || !source.IsRunning() || source.IsPaused() || source.IsWatchtower() {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), config.CreateStartTimeout())
	defer cancel()
	for _, id := range []container.ContainerID{source.ID(), failedID} {
		if _, err := client.GetContainer(ctx, id); !cerrdefs.IsNotFound(err) {
			return
		}
	}
	current, err := client.GetContainer(ctx, container.ContainerID(source.Name()))
	if err != nil || !sameComposeService(source, current, failedID, time.Now()) {
		return
	}
	id := current.ID()
	// Recheck the state by immutable ID just before starting.
	current, err = client.GetContainer(ctx, id)
	if err != nil || !sameComposeService(source, current, failedID, time.Now()) || current.ID() != id {
		return
	}
	if err := client.StartContainerByID(ctx, id); err != nil {
		log.Error().Err(err).Msg("Could not start recreated Compose service after failed rollback")
		return
	}
	log.Warn().Str("id", id.ShortID()).Msg("Started recreated Compose service after failed rollback")
}

func sameComposeService(old, next *container.Container, failedID container.ContainerID, now time.Time) bool {
	if next == nil || !next.IsCreated() || next.IsRunning() || next.ID() == "" ||
		next.ID() == old.ID() || next.ID() == failedID || next.Name() != old.Name() ||
		next.NormalizedScope() != old.NormalizedScope() {
		return false
	}
	a, b := old.ContainerInfo(), next.ContainerInfo()
	if a == nil || a.Config == nil || b.Config == nil || a.HostConfig == nil || b.HostConfig == nil ||
		a.Config.Image == "" || a.Config.Image != b.Config.Image || b.State.Error != "" ||
		b.HostConfig.AutoRemove || a.HostConfig.RestartPolicy != b.HostConfig.RestartPolicy {
		return false
	}
	switch b.HostConfig.RestartPolicy.Name {
	case "always", "unless-stopped":
	default:
		return false
	}
	created, err := time.Parse(time.RFC3339Nano, b.Created)
	if err != nil || created.After(now) || now.Sub(created) > 2*time.Minute {
		return false
	}
	for _, field := range []string{"project", "service", "container-number", "config-hash"} {
		key := "com.docker.compose." + field
		if a.Config.Labels[key] == "" || a.Config.Labels[key] != b.Config.Labels[key] {
			return false
		}
	}
	return true
}
