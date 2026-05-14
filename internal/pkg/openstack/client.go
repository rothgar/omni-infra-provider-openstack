package openstack

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"strings"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack"
	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/flavors"
	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/servers"
	"github.com/gophercloud/gophercloud/v2/openstack/image/v2/imagedata"
	"github.com/gophercloud/gophercloud/v2/openstack/image/v2/images"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/networks"
	"go.uber.org/zap"
)

// Client wraps gophercloud clients for Nova, Glance, and Neutron.
type Client struct {
	compute  *gophercloud.ServiceClient
	image    *gophercloud.ServiceClient
	network  *gophercloud.ServiceClient
	logger   *zap.Logger
}

// NewClient creates an authenticated OpenStack client using application credentials.
func NewClient(ctx context.Context, authURL, appCredID, appCredSecret, region string, insecureSkipVerify bool, logger *zap.Logger) (*Client, error) {
	opts := gophercloud.AuthOptions{
		IdentityEndpoint:            authURL,
		ApplicationCredentialID:     appCredID,
		ApplicationCredentialSecret: appCredSecret,
	}

	provider, err := openstack.NewClient(opts.IdentityEndpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to create OpenStack provider client: %w", err)
	}

	if insecureSkipVerify {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
		provider.HTTPClient = http.Client{Transport: transport}
	}

	err = openstack.Authenticate(ctx, provider, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to authenticate with OpenStack: %w", err)
	}

	compute, err := openstack.NewComputeV2(provider, gophercloud.EndpointOpts{
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create compute client: %w", err)
	}

	imageClient, err := openstack.NewImageV2(provider, gophercloud.EndpointOpts{
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create image client: %w", err)
	}

	networkClient, err := openstack.NewNetworkV2(provider, gophercloud.EndpointOpts{
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create network client: %w", err)
	}

	return &Client{
		compute:  compute,
		image:    imageClient,
		network:  networkClient,
		logger:   logger,
	}, nil
}

// EnsureImage checks if a Glance image with the given name exists.
// If not, it downloads from sourceURL and uploads to Glance.
// Returns the image ID.
func (c *Client) EnsureImage(ctx context.Context, name, sourceURL string) (string, error) {
	// Check if image already exists by name.
	allPages, err := images.List(c.image, images.ListOpts{
		Name: name,
	}).AllPages(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to list images: %w", err)
	}

	allImages, err := images.ExtractImages(allPages)
	if err != nil {
		return "", fmt.Errorf("failed to extract images: %w", err)
	}

	for _, img := range allImages {
		if img.Name == name {
			if img.Status == "active" {
				return img.ID, nil
			}
			// Image exists but not active yet (e.g., still uploading).
			return "", fmt.Errorf("image %s exists but status is %s", name, img.Status)
		}
	}

	// Image doesn't exist, create and upload.
	c.logger.Info("creating Glance image", zap.String("name", name), zap.String("source_url", sourceURL))

	diskFormat := "raw"
	if strings.HasSuffix(sourceURL, ".qcow2") {
		diskFormat = "qcow2"
	}

	createOpts := images.CreateOpts{
		Name:            name,
		ContainerFormat: "bare",
		DiskFormat:      diskFormat,
	}

	img, err := images.Create(ctx, c.image, createOpts).Extract()
	if err != nil {
		return "", fmt.Errorf("failed to create image: %w", err)
	}

	// Download from Image Factory.
	resp, err := http.Get(sourceURL) //nolint:gosec,noctx
	if err != nil {
		return "", fmt.Errorf("failed to download image from %s: %w", sourceURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to download image: HTTP %d", resp.StatusCode)
	}

	// Upload to Glance.
	err = imagedata.Upload(ctx, c.image, img.ID, resp.Body).ExtractErr()
	if err != nil {
		return "", fmt.Errorf("failed to upload image data: %w", err)
	}

	c.logger.Info("image uploaded to Glance", zap.String("image_id", img.ID))

	return img.ID, nil
}

// CreateServer creates a Nova server with the given parameters.
func (c *Client) CreateServer(ctx context.Context, name, imageID, flavorName, networkID, userData string) (string, error) {
	createOpts := servers.CreateOpts{
		Name:      name,
		ImageRef:  imageID,
		FlavorRef: flavorName,
		Networks: []servers.Network{
			{UUID: networkID},
		},
		UserData:       []byte(userData),
		ConfigDrive:    gophercloud.Enabled,
	}

	server, err := servers.Create(ctx, c.compute, createOpts, nil).Extract()
	if err != nil {
		return "", fmt.Errorf("failed to create server: %w", err)
	}

	return server.ID, nil
}

// GetServer returns the server with the given ID.
func (c *Client) GetServer(ctx context.Context, serverID string) (*servers.Server, error) {
	server, err := servers.Get(ctx, c.compute, serverID).Extract()
	if err != nil {
		return nil, fmt.Errorf("failed to get server %s: %w", serverID, err)
	}

	return server, nil
}

// DeleteServer deletes the server with the given ID.
// Returns nil if the server is already deleted (404).
func (c *Client) DeleteServer(ctx context.Context, serverID string) error {
	err := servers.Delete(ctx, c.compute, serverID).ExtractErr()
	if err != nil {
		if gophercloud.ResponseCodeIs(err, http.StatusNotFound) {
			return nil
		}

		return fmt.Errorf("failed to delete server %s: %w", serverID, err)
	}

	return nil
}

// GetNetworkID resolves a network name to its UUID.
// If the input is already a UUID, it tries to get the network directly.
func (c *Client) GetNetworkID(ctx context.Context, nameOrID string) (string, error) {
	// First try to list by name.
	allPages, err := networks.List(c.network, networks.ListOpts{
		Name: nameOrID,
	}).AllPages(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to list networks: %w", err)
	}

	allNetworks, err := networks.ExtractNetworks(allPages)
	if err != nil {
		return "", fmt.Errorf("failed to extract networks: %w", err)
	}

	if len(allNetworks) == 1 {
		return allNetworks[0].ID, nil
	}

	if len(allNetworks) > 1 {
		return "", fmt.Errorf("multiple networks found with name %q", nameOrID)
	}

	// No network found by name, try as ID directly.
	net, err := networks.Get(ctx, c.network, nameOrID).Extract()
	if err != nil {
		return "", fmt.Errorf("network %q not found by name or ID: %w", nameOrID, err)
	}

	return net.ID, nil
}

// GetServerByName returns the server with the given name, or nil if not found.
func (c *Client) GetServerByName(ctx context.Context, name string) (*servers.Server, error) {
	allPages, err := servers.List(c.compute, servers.ListOpts{Name: name}).AllPages(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list servers by name %q: %w", name, err)
	}

	allServers, err := servers.ExtractServers(allPages)
	if err != nil {
		return nil, fmt.Errorf("failed to extract servers: %w", err)
	}

	for _, s := range allServers {
		if s.Name == name {
			return &s, nil
		}
	}

	return nil, nil
}

// ListFlavors returns all available flavor names.
func (c *Client) ListFlavors(ctx context.Context) ([]string, error) {
	allPages, err := flavors.ListDetail(c.compute, flavors.ListOpts{}).AllPages(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list flavors: %w", err)
	}

	allFlavors, err := flavors.ExtractFlavors(allPages)
	if err != nil {
		return nil, fmt.Errorf("failed to extract flavors: %w", err)
	}

	names := make([]string, 0, len(allFlavors))
	for _, f := range allFlavors {
		names = append(names, f.Name)
	}

	return names, nil
}

// ListNetworks returns all available network names.
func (c *Client) ListNetworks(ctx context.Context) ([]string, error) {
	allPages, err := networks.List(c.network, networks.ListOpts{}).AllPages(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list networks: %w", err)
	}

	allNetworks, err := networks.ExtractNetworks(allPages)
	if err != nil {
		return nil, fmt.Errorf("failed to extract networks: %w", err)
	}

	names := make([]string, 0, len(allNetworks))
	for _, n := range allNetworks {
		names = append(names, n.Name)
	}

	return names, nil
}

// GetImageStatus returns the status of the given image.
func (c *Client) GetImageStatus(ctx context.Context, imageID string) (string, error) {
	img, err := images.Get(ctx, c.image, imageID).Extract()
	if err != nil {
		return "", fmt.Errorf("failed to get image %s: %w", imageID, err)
	}

	return string(img.Status), nil
}

