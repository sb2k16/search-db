package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// Config represents the application configuration
type Config struct {
	Environment string     `mapstructure:"environment"`
	REST        RESTConfig `mapstructure:"rest"`
	GRPC        GRPCConfig `mapstructure:"grpc"`
	DataNodes   DataNodesConfig `mapstructure:"datanodes"`
	Logging     LoggingConfig `mapstructure:"logging"`
	Metrics     MetricsConfig `mapstructure:"metrics"`
}

// RESTConfig represents REST API configuration
type RESTConfig struct {
	Port int    `mapstructure:"port"`
	Host string `mapstructure:"host"`
}

// GRPCConfig represents gRPC configuration
type GRPCConfig struct {
	Port int    `mapstructure:"port"`
	Host string `mapstructure:"host"`
}

// DataNodesConfig represents DataNode configuration
type DataNodesConfig struct {
	Endpoints []string `mapstructure:"endpoints"`
	Timeout   int      `mapstructure:"timeout"` // in seconds
}

// LoggingConfig represents logging configuration
type LoggingConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"` // json, text
}

// MetricsConfig represents metrics configuration
type MetricsConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Path    string `mapstructure:"path"`
}

// Load loads configuration from file and environment variables
func Load() (*Config, error) {
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(".")
	viper.AddConfigPath("./config")
	viper.AddConfigPath("/etc/neurfind")

	// Set defaults
	setDefaults()

	// Read environment variables
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	// Read config file
	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
		// Config file not found, use defaults and environment variables
	}

	var config Config
	if err := viper.Unmarshal(&config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Validate configuration
	if err := validateConfig(&config); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}

	return &config, nil
}

// setDefaults sets default configuration values
func setDefaults() {
	// Environment
	viper.SetDefault("environment", "development")

	// REST API
	viper.SetDefault("rest.port", 8080)
	viper.SetDefault("rest.host", "0.0.0.0")

	// gRPC
	viper.SetDefault("grpc.port", 50051)
	viper.SetDefault("grpc.host", "0.0.0.0")

	// DataNodes
	viper.SetDefault("datanodes.endpoints", []string{"localhost:50051"})
	viper.SetDefault("datanodes.timeout", 30)

	// Logging
	viper.SetDefault("logging.level", "info")
	viper.SetDefault("logging.format", "json")

	// Metrics
	viper.SetDefault("metrics.enabled", true)
	viper.SetDefault("metrics.path", "/metrics")
}

// validateConfig validates the configuration
func validateConfig(config *Config) error {
	// Validate REST port
	if config.REST.Port <= 0 || config.REST.Port > 65535 {
		return fmt.Errorf("invalid REST port: %d", config.REST.Port)
	}

	// Validate gRPC port
	if config.GRPC.Port <= 0 || config.GRPC.Port > 65535 {
		return fmt.Errorf("invalid gRPC port: %d", config.GRPC.Port)
	}

	// Validate environment
	validEnvironments := []string{"development", "staging", "production"}
	valid := false
	for _, env := range validEnvironments {
		if config.Environment == env {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("invalid environment: %s", config.Environment)
	}

	// Validate logging level
	validLevels := []string{"debug", "info", "warn", "error", "fatal", "panic"}
	valid = false
	for _, level := range validLevels {
		if config.Logging.Level == level {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("invalid logging level: %s", config.Logging.Level)
	}

	// Validate logging format
	validFormats := []string{"json", "text"}
	valid = false
	for _, format := range validFormats {
		if config.Logging.Format == format {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("invalid logging format: %s", config.Logging.Format)
	}

	return nil
}

// GetDataNodeEndpoints returns the list of DataNode endpoints
func (c *Config) GetDataNodeEndpoints() []string {
	if len(c.DataNodes.Endpoints) == 0 {
		return []string{"localhost:50051"}
	}
	return c.DataNodes.Endpoints
}

// IsDevelopment returns true if running in development mode
func (c *Config) IsDevelopment() bool {
	return c.Environment == "development"
}

// IsProduction returns true if running in production mode
func (c *Config) IsProduction() bool {
	return c.Environment == "production"
} 