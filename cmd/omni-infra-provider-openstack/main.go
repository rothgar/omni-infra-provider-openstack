package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/siderolabs/omni/client/pkg/client"
	"github.com/siderolabs/omni/client/pkg/infra"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/siderolabs/omni-infra-provider-openstack/internal/pkg/openstack"
	"github.com/siderolabs/omni-infra-provider-openstack/internal/pkg/provider"
	"github.com/siderolabs/omni-infra-provider-openstack/internal/pkg/provider/data"
	"github.com/siderolabs/omni-infra-provider-openstack/internal/pkg/provider/meta"
)

//go:embed data/icon.svg
var icon []byte

type config struct {
	omniAPIEndpoint    string
	serviceAccountKey  string
	providerName       string
	providerDesc       string
	insecureSkipVerify bool

	osAuthURL              string
	osAppCredID            string
	osAppCredSecret        string
	osRegion               string
	osInsecureSkipVerify   bool
}

func main() {
	if err := app(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func app() error {
	var cfg config

	cmd := &cobra.Command{
		Use:   "omni-infra-provider-openstack",
		Short: "Omni infrastructure provider for OpenStack",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd.Context(), cfg)
		},
		SilenceUsage: true,
	}

	flags := cmd.Flags()

	flags.StringVar(&cfg.omniAPIEndpoint, "omni-api-endpoint", "", "the endpoint of the Omni API (env: OMNI_ENDPOINT)")
	flags.StringVar(&cfg.serviceAccountKey, "omni-service-account-key", "", "the service account key for Omni (env: OMNI_SERVICE_ACCOUNT_KEY)")
	flags.StringVar(&meta.ProviderID, "id", meta.ProviderID, "the ID of the provider")
	flags.StringVar(&cfg.providerName, "provider-name", "OpenStack", "the name of the provider")
	flags.StringVar(&cfg.providerDesc, "provider-description", "OpenStack infrastructure provider", "the description of the provider")
	flags.BoolVar(&cfg.insecureSkipVerify, "insecure-skip-verify", false, "skip TLS verification for Omni API")

	flags.StringVar(&cfg.osAuthURL, "os-auth-url", "", "OpenStack auth URL (env: OS_AUTH_URL)")
	flags.StringVar(&cfg.osAppCredID, "os-application-credential-id", "", "OpenStack application credential ID (env: OS_APPLICATION_CREDENTIAL_ID)")
	flags.StringVar(&cfg.osAppCredSecret, "os-application-credential-secret", "", "OpenStack application credential secret (env: OS_APPLICATION_CREDENTIAL_SECRET)")
	flags.StringVar(&cfg.osRegion, "os-region-name", "", "OpenStack region name (env: OS_REGION_NAME)")
	flags.BoolVar(&cfg.osInsecureSkipVerify, "os-insecure", false, "skip TLS verification for OpenStack API")

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	return cmd.ExecuteContext(ctx)
}

func run(ctx context.Context, cfg config) error {
	logConfig := zap.NewProductionConfig()
	logConfig.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder

	logger, err := logConfig.Build()
	if err != nil {
		return fmt.Errorf("failed to create logger: %w", err)
	}

	if cfg.omniAPIEndpoint == "" {
		cfg.omniAPIEndpoint = os.Getenv("OMNI_ENDPOINT")
	}

	if cfg.serviceAccountKey == "" {
		cfg.serviceAccountKey = os.Getenv("OMNI_SERVICE_ACCOUNT_KEY")
	}

	if cfg.osAuthURL == "" {
		cfg.osAuthURL = os.Getenv("OS_AUTH_URL")
	}

	if cfg.osAppCredID == "" {
		cfg.osAppCredID = os.Getenv("OS_APPLICATION_CREDENTIAL_ID")
	}

	if cfg.osAppCredSecret == "" {
		cfg.osAppCredSecret = os.Getenv("OS_APPLICATION_CREDENTIAL_SECRET")
	}

	if cfg.osRegion == "" {
		cfg.osRegion = os.Getenv("OS_REGION_NAME")
	}

	if cfg.omniAPIEndpoint == "" {
		return errors.New("omni API endpoint is required (--omni-api-endpoint or OMNI_ENDPOINT)")
	}

	if cfg.serviceAccountKey == "" {
		return errors.New("service account key is required (--omni-service-account-key or OMNI_SERVICE_ACCOUNT_KEY)")
	}

	if cfg.osAuthURL == "" {
		return errors.New("OpenStack auth URL is required (--os-auth-url or OS_AUTH_URL)")
	}

	if cfg.osAppCredID == "" {
		return errors.New("OpenStack application credential ID is required (--os-application-credential-id or OS_APPLICATION_CREDENTIAL_ID)")
	}

	if cfg.osAppCredSecret == "" {
		return errors.New("OpenStack application credential secret is required (--os-application-credential-secret or OS_APPLICATION_CREDENTIAL_SECRET)")
	}

	osClient, err := openstack.NewClient(ctx, cfg.osAuthURL, cfg.osAppCredID, cfg.osAppCredSecret, cfg.osRegion, cfg.osInsecureSkipVerify, logger)
	if err != nil {
		return fmt.Errorf("failed to create OpenStack client: %w", err)
	}

	provisioner := provider.NewProvisioner(osClient)

	ip, err := infra.NewProvider(meta.ProviderID, provisioner, infra.ProviderConfig{
		Name:        cfg.providerName,
		Description: cfg.providerDesc,
		Icon:        base64.RawStdEncoding.EncodeToString(icon),
		Schema:      string(data.Schema),
	})
	if err != nil {
		return fmt.Errorf("failed to create infra provider: %w", err)
	}

	var clientOptions []client.Option

	if cfg.insecureSkipVerify {
		clientOptions = append(clientOptions, client.WithInsecureSkipTLSVerify(true))
	}

	clientOptions = append(clientOptions, client.WithServiceAccount(cfg.serviceAccountKey))

	logger.Info("starting infrastructure provider",
		zap.String("provider_id", meta.ProviderID),
		zap.String("omni_endpoint", cfg.omniAPIEndpoint),
	)

	return ip.Run(ctx, logger,
		infra.WithOmniEndpoint(cfg.omniAPIEndpoint),
		infra.WithClientOptions(clientOptions...),
		infra.WithEncodeRequestIDsIntoTokens(),
	)
}
