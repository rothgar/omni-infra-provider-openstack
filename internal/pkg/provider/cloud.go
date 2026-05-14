package provider

import (
	"context"

	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/servers"
)

// Cloud is the interface for OpenStack operations used by the provisioner.
type Cloud interface {
	EnsureImage(ctx context.Context, name, sourceURL string) (string, error)
	GetImageStatus(ctx context.Context, imageID string) (string, error)
	CreateServer(ctx context.Context, name, imageID, flavorName, networkID, userData string) (string, error)
	GetServer(ctx context.Context, serverID string) (*servers.Server, error)
	DeleteServer(ctx context.Context, serverID string) error
	GetNetworkID(ctx context.Context, nameOrID string) (string, error)
	ListFlavors(ctx context.Context) ([]string, error)
	ListNetworks(ctx context.Context) ([]string, error)
	GetServerByName(ctx context.Context, name string) (*servers.Server, error)
}
