package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack/compute/v2/servers"
	"go.uber.org/zap"

	"github.com/siderolabs/omni-infra-provider-openstack/api/specs"
	"github.com/siderolabs/omni-infra-provider-openstack/internal/pkg/provider/resources"
)

type mockCloud struct {
	ensureImageFn    func(ctx context.Context, name, sourceURL string) (string, error)
	getImageStatusFn func(ctx context.Context, imageID string) (string, error)
	createServerFn   func(ctx context.Context, name, imageID, flavorName, networkID, userData string) (string, error)
	getServerFn      func(ctx context.Context, serverID string) (*servers.Server, error)
	deleteServerFn   func(ctx context.Context, serverID string) error
	getNetworkIDFn   func(ctx context.Context, nameOrID string) (string, error)
	listFlavorsFn      func(ctx context.Context) ([]string, error)
	listNetworksFn     func(ctx context.Context) ([]string, error)
	getServerByNameFn  func(ctx context.Context, name string) (*servers.Server, error)
}

func (m *mockCloud) EnsureImage(ctx context.Context, name, sourceURL string) (string, error) {
	if m.ensureImageFn != nil {
		return m.ensureImageFn(ctx, name, sourceURL)
	}
	return "img-123", nil
}

func (m *mockCloud) GetImageStatus(ctx context.Context, imageID string) (string, error) {
	if m.getImageStatusFn != nil {
		return m.getImageStatusFn(ctx, imageID)
	}
	return "active", nil
}

func (m *mockCloud) CreateServer(ctx context.Context, name, imageID, flavorName, networkID, userData string) (string, error) {
	if m.createServerFn != nil {
		return m.createServerFn(ctx, name, imageID, flavorName, networkID, userData)
	}
	return "srv-456", nil
}

func (m *mockCloud) GetServer(ctx context.Context, serverID string) (*servers.Server, error) {
	if m.getServerFn != nil {
		return m.getServerFn(ctx, serverID)
	}
	return &servers.Server{ID: serverID, Status: "ACTIVE"}, nil
}

func (m *mockCloud) DeleteServer(ctx context.Context, serverID string) error {
	if m.deleteServerFn != nil {
		return m.deleteServerFn(ctx, serverID)
	}
	return nil
}

func (m *mockCloud) GetNetworkID(ctx context.Context, nameOrID string) (string, error) {
	if m.getNetworkIDFn != nil {
		return m.getNetworkIDFn(ctx, nameOrID)
	}
	return "net-789", nil
}

func (m *mockCloud) ListFlavors(ctx context.Context) ([]string, error) {
	if m.listFlavorsFn != nil {
		return m.listFlavorsFn(ctx)
	}
	return []string{"m1.small", "m1.medium", "m1.large"}, nil
}

func (m *mockCloud) ListNetworks(ctx context.Context) ([]string, error) {
	if m.listNetworksFn != nil {
		return m.listNetworksFn(ctx)
	}
	return []string{"External", "internal"}, nil
}

func (m *mockCloud) GetServerByName(ctx context.Context, name string) (*servers.Server, error) {
	if m.getServerByNameFn != nil {
		return m.getServerByNameFn(ctx, name)
	}
	return nil, nil
}

func testLogger() *zap.Logger {
	l, _ := zap.NewDevelopment()
	return l
}

func newTestMachine(spec *specs.MachineSpec) *resources.Machine {
	m := resources.NewMachine("test", "test-id")
	*m.TypedSpec().Value = *spec
	return m
}

// verify mockCloud satisfies Cloud interface at compile time.
var _ Cloud = (*mockCloud)(nil)

func TestNewProvisioner(t *testing.T) {
	mock := &mockCloud{}
	p := NewProvisioner(mock)
	if p == nil {
		t.Fatal("expected non-nil provisioner")
	}
	if p.osClient != mock {
		t.Fatal("expected osClient to be set")
	}
}

func TestProvisionSteps(t *testing.T) {
	p := NewProvisioner(&mockCloud{})
	steps := p.ProvisionSteps()

	expected := []string{"createSchematic", "ensureImage", "createServer", "waitForServer"}
	if len(steps) != len(expected) {
		t.Fatalf("expected %d steps, got %d", len(expected), len(steps))
	}

	for i, step := range steps {
		if step.Name() != expected[i] {
			t.Errorf("step %d: expected %q, got %q", i, expected[i], step.Name())
		}
	}
}

func TestDeprovision_NilMachine(t *testing.T) {
	p := NewProvisioner(&mockCloud{})
	err := p.Deprovision(context.Background(), testLogger(), nil, nil)
	if err != nil {
		t.Fatalf("expected nil error for nil machine, got: %v", err)
	}
}

func TestDeprovision_EmptyServerID(t *testing.T) {
	p := NewProvisioner(&mockCloud{})
	machine := newTestMachine(&specs.MachineSpec{})
	err := p.Deprovision(context.Background(), testLogger(), machine, nil)
	if err != nil {
		t.Fatalf("expected nil error for empty server ID, got: %v", err)
	}
}

func TestDeprovision_DeleteAndGone(t *testing.T) {
	deleteCalled := false
	mock := &mockCloud{
		deleteServerFn: func(_ context.Context, serverID string) error {
			deleteCalled = true
			if serverID != "srv-123" {
				t.Errorf("expected server ID srv-123, got %s", serverID)
			}
			return nil
		},
		getServerFn: func(_ context.Context, _ string) (*servers.Server, error) {
			return nil, gophercloud.ErrUnexpectedResponseCode{Actual: 404}
		},
	}

	p := NewProvisioner(mock)
	machine := newTestMachine(&specs.MachineSpec{ServerId: "srv-123"})
	err := p.Deprovision(context.Background(), testLogger(), machine, nil)
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	if !deleteCalled {
		t.Fatal("expected DeleteServer to be called")
	}
}

func TestDeprovision_ServerStillExists(t *testing.T) {
	mock := &mockCloud{
		deleteServerFn: func(_ context.Context, _ string) error {
			return nil
		},
		getServerFn: func(_ context.Context, serverID string) (*servers.Server, error) {
			return &servers.Server{ID: serverID, Status: "ACTIVE"}, nil
		},
	}

	p := NewProvisioner(mock)
	machine := newTestMachine(&specs.MachineSpec{ServerId: "srv-123"})
	err := p.Deprovision(context.Background(), testLogger(), machine, nil)
	// Should return a retry error when server still exists after delete.
	if err == nil {
		t.Fatal("expected non-nil error (retry)")
	}
}

func TestDeprovision_DeleteFails(t *testing.T) {
	mock := &mockCloud{
		deleteServerFn: func(_ context.Context, _ string) error {
			return fmt.Errorf("api error")
		},
	}

	p := NewProvisioner(mock)
	machine := newTestMachine(&specs.MachineSpec{ServerId: "srv-123"})
	err := p.Deprovision(context.Background(), testLogger(), machine, nil)
	if err == nil {
		t.Fatal("expected error")
	}

	if err.Error() != "api error" {
		t.Fatalf("expected %q, got %q", "api error", err.Error())
	}
}
