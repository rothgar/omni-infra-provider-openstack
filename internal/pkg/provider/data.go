package provider

// Data is the provider custom machine config.
type Data struct {
	Flavor  string `yaml:"flavor"`
	Network string `yaml:"network"`
}
