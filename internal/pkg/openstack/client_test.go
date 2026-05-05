package openstack

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gophercloud/gophercloud/v2"
	"go.uber.org/zap"
)

func testClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()

	ts := httptest.NewServer(handler)

	provider := &gophercloud.ProviderClient{
		TokenID:    "test-token",
		HTTPClient: *http.DefaultClient,
	}

	endpoint := ts.URL + "/"

	compute := &gophercloud.ServiceClient{
		ProviderClient: provider,
		Endpoint:       endpoint,
	}
	image := &gophercloud.ServiceClient{
		ProviderClient: provider,
		Endpoint:       endpoint,
	}
	network := &gophercloud.ServiceClient{
		ProviderClient: provider,
		Endpoint:       endpoint,
	}

	logger, _ := zap.NewDevelopment()

	return &Client{
		compute: compute,
		image:   image,
		network: network,
		logger:  logger,
	}, ts
}

func TestGetServer(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /servers/srv-123", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"server": {"id": "srv-123", "status": "ACTIVE", "name": "test-server"}}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	server, err := client.GetServer(context.Background(), "srv-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if server.ID != "srv-123" {
		t.Errorf("expected ID srv-123, got %s", server.ID)
	}
	if server.Status != "ACTIVE" {
		t.Errorf("expected status ACTIVE, got %s", server.Status)
	}
}

func TestGetServer_NotFound(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /servers/srv-gone", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"itemNotFound": {"message": "not found"}}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	_, err := client.GetServer(context.Background(), "srv-gone")
	if err == nil {
		t.Fatal("expected error for missing server")
	}
}

func TestDeleteServer(t *testing.T) {
	deleteCalled := false
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /servers/srv-123", func(w http.ResponseWriter, _ *http.Request) {
		deleteCalled = true
		w.WriteHeader(http.StatusNoContent)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	err := client.DeleteServer(context.Background(), "srv-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !deleteCalled {
		t.Fatal("expected DELETE to be called")
	}
}

func TestDeleteServer_AlreadyGone(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /servers/srv-gone", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"itemNotFound": {"message": "not found"}}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	err := client.DeleteServer(context.Background(), "srv-gone")
	if err != nil {
		t.Fatalf("expected nil error for 404, got: %v", err)
	}
}

func TestCreateServer(t *testing.T) {
	var receivedBody map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("POST /servers", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&receivedBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"server": {"id": "new-srv-id", "status": "BUILD"}}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	id, err := client.CreateServer(context.Background(), "test-server", "img-1", "m1.large", "net-1", "userdata")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "new-srv-id" {
		t.Errorf("expected server ID new-srv-id, got %s", id)
	}

	serverBody, ok := receivedBody["server"].(map[string]any)
	if !ok {
		t.Fatal("expected server key in request body")
	}
	if serverBody["name"] != "test-server" {
		t.Errorf("expected name test-server, got %v", serverBody["name"])
	}
	if serverBody["imageRef"] != "img-1" {
		t.Errorf("expected imageRef img-1, got %v", serverBody["imageRef"])
	}
	if serverBody["flavorRef"] != "m1.large" {
		t.Errorf("expected flavorRef m1.large, got %v", serverBody["flavorRef"])
	}
}

func TestGetNetworkID_ByName(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /networks", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		w.Header().Set("Content-Type", "application/json")
		if name == "External" {
			fmt.Fprint(w, `{"networks": [{"id": "net-ext-id", "name": "External"}]}`)
		} else {
			fmt.Fprint(w, `{"networks": []}`)
		}
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	id, err := client.GetNetworkID(context.Background(), "External")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "net-ext-id" {
		t.Errorf("expected net-ext-id, got %s", id)
	}
}

func TestGetNetworkID_MultipleMatches(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /networks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"networks": [{"id": "net-1", "name": "dup"}, {"id": "net-2", "name": "dup"}]}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	_, err := client.GetNetworkID(context.Background(), "dup")
	if err == nil {
		t.Fatal("expected error for multiple networks")
	}
}

func TestGetNetworkID_ByID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /networks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"networks": []}`)
	})
	mux.HandleFunc("GET /networks/net-uuid-123", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"network": {"id": "net-uuid-123", "name": "my-net"}}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	id, err := client.GetNetworkID(context.Background(), "net-uuid-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "net-uuid-123" {
		t.Errorf("expected net-uuid-123, got %s", id)
	}
}

func TestGetImageStatus(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /images/img-123", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id": "img-123", "status": "active", "name": "test"}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	status, err := client.GetImageStatus(context.Background(), "img-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if status != "active" {
		t.Errorf("expected active, got %s", status)
	}
}

func TestEnsureImage_ExistingActive(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /images", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"images": [{"id": "existing-id", "name": "talos-test", "status": "active"}]}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	id, err := client.EnsureImage(context.Background(), "talos-test", "https://example.com/image.qcow2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "existing-id" {
		t.Errorf("expected existing-id, got %s", id)
	}
}

func TestEnsureImage_ExistingNotActive(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /images", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"images": [{"id": "uploading-id", "name": "talos-test", "status": "saving"}]}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	_, err := client.EnsureImage(context.Background(), "talos-test", "https://example.com/image.qcow2")
	if err == nil {
		t.Fatal("expected error for non-active image")
	}
}

func TestEnsureImage_NewUpload(t *testing.T) {
	imageCreated := false
	imageUploaded := false

	// Start an image source server that serves test data.
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("fake-image-data"))
	}))
	defer imageServer.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /images", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"images": []}`)
	})
	mux.HandleFunc("POST /images", func(w http.ResponseWriter, _ *http.Request) {
		imageCreated = true
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"id": "new-img-id", "name": "talos-test", "status": "queued"}`)
	})
	mux.HandleFunc("PUT /images/new-img-id/file", func(w http.ResponseWriter, _ *http.Request) {
		imageUploaded = true
		w.WriteHeader(http.StatusNoContent)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	id, err := client.EnsureImage(context.Background(), "talos-test", imageServer.URL+"/image.qcow2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "new-img-id" {
		t.Errorf("expected new-img-id, got %s", id)
	}
	if !imageCreated {
		t.Error("expected image creation API call")
	}
	if !imageUploaded {
		t.Error("expected image upload API call")
	}
}

func TestEnsureImage_DownloadFails(t *testing.T) {
	// Image source server returns 500.
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer imageServer.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /images", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"images": []}`)
	})
	mux.HandleFunc("POST /images", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"id": "new-img-id", "name": "talos-test", "status": "queued"}`)
	})

	client, ts := testClient(t, mux)
	defer ts.Close()

	_, err := client.EnsureImage(context.Background(), "talos-test", imageServer.URL+"/image.qcow2")
	if err == nil {
		t.Fatal("expected error for failed download")
	}
}
