package provider

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/siderolabs/omni/client/pkg/constants"
	"github.com/siderolabs/omni/client/pkg/infra/provision"
	"github.com/siderolabs/omni/client/pkg/omni/resources/infra"
	"go.uber.org/zap"

	"github.com/siderolabs/omni-infra-provider-openstack/internal/pkg/provider/resources"
)

// Provisioner implements the infrastructure provisioner for OpenStack.
type Provisioner struct {
	osClient Cloud
}

// NewProvisioner creates a new Provisioner.
func NewProvisioner(osClient Cloud) *Provisioner {
	return &Provisioner{
		osClient: osClient,
	}
}

// ProvisionSteps returns the ordered list of provisioning steps.
func (p *Provisioner) ProvisionSteps() []provision.Step[*resources.Machine] {
	return []provision.Step[*resources.Machine]{
		provision.NewStep("createSchematic", p.createSchematic),
		provision.NewStep("ensureImage", p.ensureImage),
		provision.NewStep("createServer", p.createServer),
		provision.NewStep("waitForServer", p.waitForServer),
	}
}

// Deprovision deletes the OpenStack server associated with the machine request.
func (p *Provisioner) Deprovision(ctx context.Context, logger *zap.Logger, machine *resources.Machine, request *infra.MachineRequest) error {
	serverID := ""

	if machine != nil {
		serverID = machine.TypedSpec().Value.ServerId
	}

	// Fallback: look up server by name using the request ID.
	// This handles the case where machine state was lost (e.g., deleted by Omni before Deprovision runs).
	if serverID == "" && request != nil {
		serverName := fmt.Sprintf("omni-%s", request.Metadata().ID())

		logger.Info("deprovision: machine state unavailable, looking up server by name", zap.String("server_name", serverName))

		server, err := p.osClient.GetServerByName(ctx, serverName)
		if err != nil {
			return fmt.Errorf("failed to look up server by name %q: %w", serverName, err)
		}

		if server == nil {
			logger.Info("deprovision: no server found by name, nothing to deprovision", zap.String("server_name", serverName))

			return nil
		}

		serverID = server.ID
		logger.Info("deprovision: found server by name", zap.String("server_name", serverName), zap.String("server_id", serverID))
	}

	if serverID == "" {
		logger.Info("deprovision: no server ID found, skipping")

		return nil
	}

	logger.Info("deprovision: deleting server", zap.String("server_id", serverID))

	if err := p.osClient.DeleteServer(ctx, serverID); err != nil {
		logger.Error("deprovision: delete request failed", zap.String("server_id", serverID), zap.Error(err))

		return err
	}

	// Verify the server is actually gone.
	server, err := p.osClient.GetServer(ctx, serverID)
	if err != nil {
		if gophercloud.ResponseCodeIs(err, http.StatusNotFound) {
			logger.Info("deprovision: server confirmed deleted", zap.String("server_id", serverID))

			return nil
		}

		logger.Warn("deprovision: error checking server status, will retry", zap.String("server_id", serverID), zap.Error(err))

		return provision.NewRetryInterval(5 * time.Second)
	}

	logger.Info("deprovision: server still exists, will retry", zap.String("server_id", serverID), zap.String("status", server.Status))

	return provision.NewRetryInterval(5 * time.Second)
}

func (p *Provisioner) createSchematic(ctx context.Context, logger *zap.Logger, pctx provision.Context[*resources.Machine]) error {
	schematicID, err := pctx.GenerateSchematicID(ctx, logger, provision.WithoutConnectionParams())
	if err != nil {
		return fmt.Errorf("failed to generate schematic ID: %w", err)
	}

	pctx.State.TypedSpec().Value.Schematic = schematicID

	return nil
}

func (p *Provisioner) ensureImage(ctx context.Context, logger *zap.Logger, pctx provision.Context[*resources.Machine]) error {
	imageID := pctx.State.TypedSpec().Value.ImageId
	if imageID != "" {
		// Check if image is active.
		status, err := p.osClient.GetImageStatus(ctx, imageID)
		if err != nil {
			return fmt.Errorf("failed to check image status: %w", err)
		}

		if status == "active" {
			return nil
		}

		logger.Info("image not yet active", zap.String("image_id", imageID), zap.String("status", status))

		return provision.NewRetryInterval(10 * time.Second)
	}

	schematic := pctx.State.TypedSpec().Value.Schematic
	talosVersion := pctx.GetTalosVersion()

	imageName := fmt.Sprintf("talos-openstack-%s-%s", schematic[:12], talosVersion)
	imageURL := fmt.Sprintf("%s/image/%s/%s/openstack-amd64.qcow2", constants.ImageFactoryBaseURL, schematic, talosVersion)

	logger.Info("ensuring Glance image",
		zap.String("name", imageName),
		zap.String("url", imageURL),
	)

	id, err := p.osClient.EnsureImage(ctx, imageName, imageURL)
	if err != nil {
		return fmt.Errorf("failed to ensure image: %w", err)
	}

	pctx.State.TypedSpec().Value.ImageId = id
	pctx.State.TypedSpec().Value.TalosVersion = talosVersion

	return nil
}

func (p *Provisioner) createServer(ctx context.Context, logger *zap.Logger, pctx provision.Context[*resources.Machine]) error {
	serverID := pctx.State.TypedSpec().Value.ServerId
	if serverID != "" {
		return nil
	}

	var data Data

	if err := pctx.UnmarshalProviderData(&data); err != nil {
		return fmt.Errorf("failed to unmarshal provider data: %w", err)
	}

	// Resolve network name to ID.
	networkID, err := p.osClient.GetNetworkID(ctx, data.Network)
	if err != nil {
		return fmt.Errorf("failed to resolve network %q: %w", data.Network, err)
	}

	imageID := pctx.State.TypedSpec().Value.ImageId
	serverName := fmt.Sprintf("omni-%s", pctx.GetRequestID())

	logger.Info("creating server",
		zap.String("name", serverName),
		zap.String("flavor", data.Flavor),
		zap.String("network_id", networkID),
		zap.String("image_id", imageID),
	)

	id, err := p.osClient.CreateServer(ctx, serverName, imageID, data.Flavor, networkID, pctx.ConnectionParams.JoinConfig)
	if err != nil {
		return fmt.Errorf("failed to create server: %w", err)
	}

	pctx.State.TypedSpec().Value.ServerId = id

	logger.Info("server created", zap.String("server_id", id))

	return provision.NewRetryInterval(10 * time.Second)
}

func (p *Provisioner) waitForServer(ctx context.Context, logger *zap.Logger, pctx provision.Context[*resources.Machine]) error {
	serverID := pctx.State.TypedSpec().Value.ServerId

	server, err := p.osClient.GetServer(ctx, serverID)
	if err != nil {
		return fmt.Errorf("failed to get server %s: %w", serverID, err)
	}

	logger.Info("server status", zap.String("server_id", serverID), zap.String("status", server.Status))

	switch server.Status {
	case "ACTIVE":
		return nil
	case "ERROR":
		return fmt.Errorf("server %s entered ERROR state", serverID)
	default:
		return provision.NewRetryInterval(10 * time.Second)
	}
}
